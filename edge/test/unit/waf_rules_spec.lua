-- M7-09 / R-WAF-01 / R-WAF-03: rule libraries and allow rules. The Lua rules answer the same shared
-- cases as the Go reference (biz.MatchWAFRule), then the order of evaluation is checked.
require('test.unit.lua_json')
local json = require('dkjson')
local rules = require('cdn.waf.rules')

local function fixture()
    local file = assert(io.open('test/fixtures/waf-rules.json', 'rb'))
    local raw = file:read('*a')
    file:close()
    return assert(json.decode(raw))
end

-- Fixture regex patterns stay in the subset RE2, PCRE and Lua patterns share.
local function lua_regex(subject, pattern) return subject:find(pattern) ~= nil end

local function rule_of(id, action, groups, extra)
    local r = { id = id, name = 'rule ' .. id, action = action, matcher_groups = groups }
    for k, v in pairs(extra or {}) do r[k] = v end
    return r
end

local function one(field, op, value, key)
    return { { matcher = { { field = field, op = op, value = value and { value } or nil, key = key } } } }
end

describe('M7-09 waf.rules shared fixtures', function()
    local data = fixture()
    assert(#data.cases >= 60)
    for _, case in ipairs(data.cases) do
        it(case.name, function()
            local groups = {}
            for _, g in ipairs(case.groups) do groups[#groups + 1] = { matcher = g } end
            local rule = rule_of('r1', 'observe', groups)
            rules.validate_rule(rule)
            local facts = {}
            for k, v in pairs(data.request) do facts[k] = v end
            assert.are.equal(case.want, rules.rule_matches(rule, facts, data.now_epoch, lua_regex))
        end)
    end
end)

describe('M7-09 waf.rules evaluation order (R-WAF-01)', function()
    local facts = { path = '/admin', method = 'GET', ip = '203.0.113.9', headers = {}, args = {}, cookies = {} }
    local function lib(name, list) return { name = name, rules = list } end

    it('an allow rule ends all checking before any library rule', function()
        local waf = { allow = { rule_of('a1', 'pass', one('ip', 'eq', '203.0.113.9')) }, libraries = { '1' } }
        local libs = { ['1'] = lib('L1', { rule_of('p1', 'protect', one('path', 'prefix', '/admin')) }) }
        local out = rules.evaluate(waf, libs, facts, 0, lua_regex)
        assert.are.equal('pass', out.verdict)
        assert.are.equal('a1', out.rule)
        assert.are.equal(0, #out.events)
    end)

    it('a pass rule of a library skips the later libraries and rules', function()
        local waf = { libraries = { '1', '2' } }
        local libs = {
            ['1'] = lib('L1', { rule_of('o1', 'observe', one('method', 'eq', 'GET')), rule_of('x', 'pass', one('path', 'eq', '/admin')),
                rule_of('never', 'protect', one('path', 'eq', '/admin')) }),
            ['2'] = lib('L2', { rule_of('p2', 'protect', one('path', 'eq', '/admin')) }),
        }
        local out = rules.evaluate(waf, libs, facts, 0, lua_regex)
        assert.are.equal('pass', out.verdict)
        assert.are.equal(1, #out.events, 'the observe before the pass is still recorded in events')
    end)

    it('libraries run in the order the site chose, rules in library order, the first protect answers', function()
        local libs = {
            ['1'] = lib('L1', { rule_of('a', 'protect', one('path', 'eq', '/admin'), { action_config = { status = 404 } }) }),
            ['2'] = lib('L2', { rule_of('b', 'protect', one('path', 'eq', '/admin'), { action_config = { status = 444 } }) }),
        }
        local first = rules.evaluate({ libraries = { '1', '2' } }, libs, facts, 0, lua_regex)
        assert.are.equal('block', first.verdict)
        assert.are.equal(404, first.response.status)
        assert.are.equal('L1', first.events[1].module)
        assert.are.equal('block', first.events[1].action)
        local swapped = rules.evaluate({ libraries = { '2', '1' } }, libs, facts, 0, lua_regex)
        assert.are.equal(444, swapped.response.status)
    end)

    it('a protect answer defaults to 403 and a redirect keeps its address', function()
        local libs = { ['1'] = lib('L1', { rule_of('a', 'protect', one('path', 'eq', '/admin')) }),
            ['2'] = lib('L2', { rule_of('b', 'protect', one('path', 'eq', '/admin'), { action_config = { status = 302, location = '/blocked' } }) }) }
        assert.are.equal(403, rules.evaluate({ libraries = { '1' } }, libs, facts, 0, lua_regex).response.status)
        local redirect = rules.evaluate({ libraries = { '2' } }, libs, facts, 0, lua_regex).response
        assert.are.equal(302, redirect.status)
        assert.are.equal('/blocked', redirect.location)
    end)

    it('observe only records: no block, and the next rules still run (R-WAF-03)', function()
        local libs = { ['1'] = lib('L1', { rule_of('o', 'observe', one('path', 'eq', '/admin')),
            rule_of('o2', 'observe', one('method', 'eq', 'GET')) }) }
        local out = rules.evaluate({ libraries = { '1' } }, libs, facts, 0, lua_regex)
        assert.are.equal('none', out.verdict)
        assert.are.equal(2, #out.events)
        assert.are.equal('observe', out.events[1].action)
        assert.are.equal('rule', out.events[1].attack)
        assert.are.equal('o', out.events[1].location)
    end)

    it('disabled rules and unknown or removed libraries are skipped', function()
        local libs = { ['1'] = lib('L1', { rule_of('off', 'protect', one('path', 'eq', '/admin'), { enable = false }) }) }
        assert.are.equal('none', rules.evaluate({ libraries = { '1', '9' } }, libs, facts, 0, lua_regex).verdict)
        assert.are.equal('none', rules.evaluate({}, libs, facts, 0, lua_regex).verdict)
        local off_allow = { allow = { rule_of('a', 'pass', one('path', 'eq', '/admin'), { enable = false }) } }
        assert.are.equal('none', rules.evaluate(off_allow, libs, facts, 0, lua_regex).verdict)
    end)

    it('does not read the headers, arguments or body when no rule asks for them', function()
        local read = {}
        local lazy = { path = '/admin', headers = function() read.headers = true; return {} end,
            args = function() read.args = true; return {} end, body = function() read.body = true; return '' end }
        local libs = { ['1'] = lib('L1', { rule_of('a', 'protect', one('path', 'eq', '/admin')) }) }
        rules.evaluate({ libraries = { '1' } }, libs, lazy, 0, lua_regex)
        assert.is_nil(read.headers or read.args or read.body)
        local needs = { ['1'] = lib('L1', { rule_of('b', 'observe', one('arg', 'eq', 'x', 'id')) }) }
        local twice = 0
        local again = { path = '/', args = function() twice = twice + 1; return { id = { 'x' } } end }
        rules.evaluate({ libraries = { '1' } }, { ['1'] = lib('L1', { needs['1'].rules[1], needs['1'].rules[1] }) }, again, 0, lua_regex)
        assert.are.equal(1, twice, 'a lazy fact is read once')
    end)
end)

describe('M7-09 waf.rules validation', function()
    local ok = rule_of('r1', 'protect', one('path', 'eq', '/x'))

    it('accepts the delivered shape', function()
        rules.validate_rules({ ok })
        rules.validate_libraries({ ['7'] = { name = 'L', rules = { ok } } })
        rules.validate_site({ libraries = { '7' }, allow = { rule_of('a', 'pass', one('ip', 'eq', '1.1.1.1')) },
            auto_ban = { enabled = true, window_seconds = 60, threshold = 20, ban_seconds = 600 } }, { ['7'] = {} })
    end)

    it('refuses a malformed rule, library list or site section', function()
        local function refused(fn) assert.is_false((pcall(fn))) end
        refused(function() rules.validate_rule(rule_of('r', 'block', one('path', 'eq', '/x'))) end)
        refused(function() rules.validate_rule(rule_of('r', 'pass', {})) end)
        refused(function() rules.validate_rule(rule_of('r', 'pass', one('nope', 'eq', 'x'))) end)
        refused(function() rules.validate_rule(rule_of('r', 'pass', one('header', 'eq', 'x'))) end)
        refused(function() rules.validate_rule(rule_of('r', 'pass', one('path', 'like', 'x'))) end)
        refused(function() rules.validate_rule(rule_of('r', 'protect', one('path', 'eq', 'x'), { action_config = { status = 200 } })) end)
        refused(function() rules.validate_rule(rule_of('r', 'pass', { { matcher = { { field = 'path', op = 'eq' } } } })) end)
        refused(function() rules.validate_libraries({ ['x'] = { name = 'L', rules = {} } }) end)
        refused(function() rules.validate_site({ libraries = { '9' } }, { ['7'] = {} }) end)
        refused(function() rules.validate_site({ allow = { ok } }, {}) end)
        refused(function() rules.validate_site({ auto_ban = { enabled = true, window_seconds = 1, threshold = 1, ban_seconds = 60 } }, {}) end)
    end)
    it('M7-10 turns the bundle list of libraries into a table by id', function()
        local list = rules.index_libraries({ { id = '7', name = 'L', rules = { ok } }, { id = '9', name = 'M', rules = {} } })
        assert.equal('L', list['7'].name)
        assert.equal(1, #list['7'].rules)
        assert.same({}, list['9'].rules)
        assert.same({}, rules.index_libraries({}))
        local indexed = { ['7'] = { name = 'L', rules = {} } }
        assert.equal(indexed, rules.index_libraries(indexed))
        assert.has_error(function() rules.index_libraries({ { id = '7', name = 'a', rules = {} }, { id = '7', name = 'b', rules = {} } }) end)
        assert.has_error(function() rules.index_libraries({ { name = 'a', rules = {} } }) end)
    end)

    it('M7-10 policy validation indexes the libraries before anything reads them', function()
        local policy = require('cdn.policy')
        local value = { schema_version = 1, node = { id = '1' }, error_pages = {}, streams = {}, sites = {},
            waf_libraries = { { id = '7', name = 'L', rules = { ok } } } }
        assert.equal(value, policy.validate(value))
        assert.equal('L', value.waf_libraries['7'].name)
        assert.equal(value, policy.validate(value), 'a second validation of the indexed table passes')
        assert.has_error(function()
            policy.validate({ schema_version = 1, node = { id = '1' }, error_pages = {}, streams = {}, sites = {},
                waf_libraries = { { id = 'x', name = 'L', rules = {} } } })
        end)
    end)
end)
