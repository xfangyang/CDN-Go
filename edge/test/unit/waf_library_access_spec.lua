-- M7-09 / R-WAF-01 / R-WAF-03 / R-WAF-04: the glue with rule libraries, allow rules and the automatic ban.
require('test.unit.lua_json')

local previous, out, access, now

local function fake_dict()
    local data, lists = {}, {}
    local dict = {}
    function dict.get(_, key) return data[key] end
    function dict.set(_, key, value) data[key] = value; return true end
    function dict.delete(_, key) data[key] = nil end
    function dict.incr(_, key, by, init)
        data[key] = (data[key] or init or 0) + by
        return data[key]
    end
    function dict.rpush(_, key, value)
        lists[key] = lists[key] or {}
        table.insert(lists[key], value)
        return #lists[key]
    end
    function dict.lpop(_, key) return lists[key] and table.remove(lists[key], 1) end
    dict.lists = lists
    return dict
end

local function install(options)
    options = options or {}
    out = { header = {}, printed = '', exit = nil, redirect = nil }
    now = options.now or 1000
    _G.ngx = {
        var = { request_uri = options.uri or '/p?id=1', request_id = 'req-1', host = 'www.example.com', uri = '/p', scheme = 'https' },
        ctx = {}, header = out.header,
        req = {
            get_method = function() return options.method or 'GET' end,
            get_headers = function() return options.headers or {} end,
            get_uri_args = function() return options.args or {} end,
            get_post_args = function() return {} end,
            read_body = function() end, get_body_data = function() return options.body end, get_body_file = function() end,
        },
        print = function(text) out.printed = out.printed .. text end,
        exit = function(code) out.exit = code; return code end,
        redirect = function(location, status) out.redirect = { location = location, status = status } end,
        status = 0, config = { subsystem = 'http' }, now = function() return now end,
        shared = { cdn_cc = options.dict or fake_dict() },
        re = { find = function(subject, pattern) return subject:find(pattern) end },
    }
    local value = { firewall = options.firewall, sites = {}, waf_libraries = options.libraries }
    package.loaded['cdn.policy'] = { value = value, pages = { waf = '<html>WAF {{request_id}}</html>', ['403'] = '403' },
        version = '1', digest = 'd' }
    for _, name in ipairs({ 'cdn.waf.access', 'cdn.error_page', 'cdn.waf.libinjection' }) do package.loaded[name] = nil end
    package.loaded['cdn.waf.libinjection'] = { load = function()
        return { sqli = function(v) return v:find("' or '1'='1", 1, true) ~= nil end, xss = function() return false end }
    end }
    access = require('cdn.waf.access')
    access.prepare({ firewall = options.firewall, sites = { { id = '7', waf = { enabled = true } } } }, '/opt/runtime')
end

local function cond(field, op, value, key)
    return { field = field, op = op, value = value and { value } or nil, key = key }
end
local function rule(id, action, conds, config)
    return { id = id, name = 'rule ' .. id, action = action, action_config = config, matcher_groups = { { matcher = conds } } }
end
local function site(waf) return { id = '7', hosts = { 'www.example.com' }, waf = waf } end
local ATTACK = "/p?id=1'%20or%20'1'='1"

describe('M7-09 WAF access with rule libraries', function()
    before_each(function() previous = _G.ngx end)
    after_each(function()
        _G.ngx = previous
        for _, name in ipairs({ 'cdn.policy', 'cdn.waf.access', 'cdn.error_page', 'cdn.waf.libinjection' }) do package.loaded[name] = nil end
    end)

    it('R-WAF-01 an allow rule skips the built-in modules too', function()
        install({ uri = ATTACK })
        local waf = { enabled = true, allow = { rule('a', 'pass', { cond('path', 'eq', '/p') }) } }
        assert.is_false(access.run(site(waf), { ip = '203.0.113.9' }))
        assert.is_nil(out.exit)
        install({ uri = ATTACK })
        assert.is_true(access.run(site({ enabled = true }), { ip = '203.0.113.9' }))
    end)

    it('R-WAF-01 a library rule answers before the built-in modules and says which library', function()
        install({ uri = ATTACK, libraries = { ['3'] = { name = 'Known CVEs', rules = { rule('c1', 'protect', { cond('path', 'eq', '/p') }) } } } })
        assert.is_true(access.run(site({ enabled = true, libraries = { '3' } }), { ip = '203.0.113.9' }))
        assert.are.equal('Known CVEs', ngx.ctx.cdn_waf[1].module)
        assert.are.equal(1, #ngx.ctx.cdn_waf, 'the modules did not run after the library blocked')
        assert.are.equal(403, out.exit)
        assert.are.equal('<html>WAF req-1</html>', out.printed)
    end)

    it('a protect rule can answer 404, 444 or a redirect', function()
        local function run(config)
            install({ libraries = { ['3'] = { name = 'L', rules = { rule('c1', 'protect', { cond('path', 'eq', '/p') }, config) } } } })
            access.run(site({ enabled = true, libraries = { '3' } }), { ip = '203.0.113.9' })
        end
        run({ status = 404 })
        assert.are.equal(404, out.exit)
        assert.are.equal('', out.printed)
        run({ status = 444 })
        assert.are.equal(444, out.exit)
        run({ status = 302, location = '/blocked' })
        assert.are.same({ location = '/blocked', status = 302 }, out.redirect)
        assert.are.equal('WAF', ngx.ctx.cdn_blocked_by)
    end)

    it('R-WAF-03 an observing rule only logs, and a clean request goes on to the modules', function()
        install({ libraries = { ['3'] = { name = 'L', rules = { rule('o', 'observe', { cond('path', 'eq', '/p') }) } } } })
        assert.is_false(access.run(site({ enabled = true, libraries = { '3' } }), { ip = '203.0.113.9' }))
        assert.are.equal('observe', ngx.ctx.cdn_waf[1].action)
        assert.is_nil(out.exit)
    end)

    it('a site with only libraries runs them although every built-in module is disabled', function()
        local modules = {}
        for _, id in ipairs({ 'sqli', 'xss', 'file_upload', 'file_include', 'cmd_injection', 'java_code', 'java_deserialization',
            'php_code', 'php_deserialization', 'ssti' }) do modules[id] = 'disabled' end
        install({ libraries = { ['3'] = { name = 'L', rules = { rule('c1', 'protect', { cond('path', 'eq', '/p') }) } } } })
        assert.is_true(access.run(site({ enabled = true, modules = modules, libraries = { '3' } }), { ip = '203.0.113.9' }))
    end)

    it('reads the facts of the request: header, argument, cookie and client address', function()
        install({ headers = { ['x-evil'] = '1', cookie = 'sid=abc; theme=dark' }, args = { debug = 'true' },
            libraries = { ['3'] = { name = 'L', rules = {
                rule('h', 'protect', { cond('header', 'eq', '1', 'X-Evil') }),
            } } } })
        assert.is_true(access.run(site({ enabled = true, libraries = { '3' } }), { ip = '203.0.113.9' }))
        install({ headers = { cookie = 'sid=abc; theme=dark' }, args = { debug = 'true' },
            libraries = { ['3'] = { name = 'L', rules = { rule('c', 'protect', { cond('cookie', 'eq', 'dark', 'theme'),
                cond('arg', 'eq', 'true', 'debug'), cond('ip', 'in_cidr', '203.0.113.0/24') }) } } } })
        assert.is_true(access.run(site({ enabled = true, libraries = { '3' } }), { ip = '203.0.113.9' }))
        install({ headers = { cookie = 'sid=abc' }, libraries = { ['3'] = { name = 'L', rules = { rule('c', 'protect',
            { cond('cookie', 'eq', 'dark', 'theme') }) } } } })
        assert.is_false(access.run(site({ enabled = true, libraries = { '3' } }), { ip = '203.0.113.9' }))
    end)
end)

describe('M7-09 WAF automatic ban', function()
    local ban = { enabled = true, window_seconds = 60, threshold = 3, ban_seconds = 600 }
    before_each(function() previous = _G.ngx end)
    after_each(function()
        _G.ngx = previous
        for _, name in ipairs({ 'cdn.policy', 'cdn.waf.access', 'cdn.error_page', 'cdn.waf.libinjection' }) do package.loaded[name] = nil end
    end)

    local function attack(dict, at, ip)
        install({ uri = ATTACK, dict = dict, now = at })
        local answered = access.run(site({ enabled = true, auto_ban = ban }), { ip = ip or '203.0.113.9' })
        return answered, out.printed
    end

    it('bans the address once the blocks reach the threshold, and then refuses even a clean request', function()
        local dict = fake_dict()
        assert.is_true(attack(dict, 1000))
        assert.is_true(attack(dict, 1001))
        assert.is_nil(dict:get('ban:7:203.0.113.9'), 'not yet')
        assert.is_true(attack(dict, 1002))
        assert.are.equal('waf:auto', dict:get('ban:7:203.0.113.9'))
        install({ uri = '/p?id=1', dict = dict, now = 1003 })
        assert.is_true(access.run(site({ enabled = true, auto_ban = ban }), { ip = '203.0.113.9' }))
        assert.are.equal('<html>WAF req-1</html>', out.printed)
        assert.are.equal('WAF', ngx.ctx.cdn_blocked_by)
        install({ uri = '/p?id=1', dict = dict, now = 1003 })
        assert.is_false(access.run(site({ enabled = true, auto_ban = ban }), { ip = '198.51.100.7' }), 'another address is not banned')
    end)

    it('reports the ban to the Agent like a CC ban, with the rule reference waf:auto', function()
        local dict = fake_dict()
        for i = 0, 2 do attack(dict, 1000 + i) end
        local event = dict:lpop('ban_events')
        local network, seconds, site_id, rule_ref = event:match('^([^|]+)|(%d+)|([^|]*)|([^|]*)|')
        assert.are.equal('203.0.113.9', network)
        assert.are.equal('600', seconds)
        assert.are.equal('7', site_id)
        assert.are.equal('waf:auto', rule_ref)
    end)

    it('R-WAF-03 observed hits never count', function()
        local dict = fake_dict()
        for i = 0, 9 do
            install({ uri = ATTACK, dict = dict, now = 1000 + i })
            assert.is_false(access.run(site({ enabled = true, auto_ban = ban, modules = { sqli = 'observe' } }), { ip = '203.0.113.9' }))
        end
        assert.is_nil(dict:get('ban:7:203.0.113.9'))
    end)

    it('blocks of a library rule count too, and the count restarts after a ban', function()
        local dict = fake_dict()
        local libs = { ['3'] = { name = 'L', rules = { rule('c1', 'protect', { cond('path', 'eq', '/p') }) } } }
        local waf = { enabled = true, libraries = { '3' }, auto_ban = ban }
        for i = 0, 2 do
            install({ dict = dict, now = 1000 + i, libraries = libs })
            access.run(site(waf), { ip = '203.0.113.9' })
        end
        assert.are.equal('waf:auto', dict:get('ban:7:203.0.113.9'))
        dict:delete('ban:7:203.0.113.9')
        install({ dict = dict, now = 1004, libraries = libs })
        access.run(site(waf), { ip = '203.0.113.9' })
        assert.is_nil(dict:get('ban:7:203.0.113.9'), 'one block after the ban is not a new ban')
    end)

    it('does nothing when the setting is off or the window has passed', function()
        local dict = fake_dict()
        for i = 0, 5 do
            install({ uri = ATTACK, dict = dict, now = 1000 + i })
            access.run(site({ enabled = true, auto_ban = { enabled = false, window_seconds = 60, threshold = 1, ban_seconds = 600 } }),
                { ip = '203.0.113.9' })
        end
        assert.is_nil(dict:get('ban:7:203.0.113.9'))
        for i = 0, 2 do attack(dict, 1000 + i * 100) end
        assert.is_nil(dict:get('ban:7:203.0.113.9'), 'three blocks in 200 seconds are below 3 per 60')
    end)
end)
