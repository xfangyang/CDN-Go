-- M7-02 / R-ACL-01 / R-CC-01: the Lua matcher answers the same shared cases as the Go reference.
require('test.unit.lua_json')
local json = require('dkjson')
local matcher = require('cdn.cc.matcher')

local function fixture()
    local file = assert(io.open('test/fixtures/cc-conditions.json', 'rb'))
    local raw = file:read('*a')
    file:close()
    return assert(json.decode(raw))
end

-- Fixture regex patterns stay in the subset RE2, PCRE and Lua patterns share.
local function lua_regex(subject, pattern) return subject:find(pattern) ~= nil end

describe('cc.matcher shared fixtures', function()
    local data = fixture()
    assert(#data.cases >= 30)
    for _, case in ipairs(data.cases) do
        it(case.name, function()
            local request = {}
            for k, v in pairs(data.request) do request[k] = v end
            for k, v in pairs(case.request or {}) do request[k] = v end
            assert.are.equal(case.want, matcher.matches(case.conditions, request, lua_regex))
        end)
    end
end)

describe('cc.matcher address parsing', function()
    it('unmaps IPv4-mapped IPv6 and rejects malformed text', function()
        assert.are.equal(4, #matcher.parse_ip('::ffff:10.1.2.3'))
        assert.are.equal(16, #matcher.parse_ip('2001:db8::1'))
        assert.are.equal(matcher.parse_ip('2001:db8::1'), matcher.parse_ip('2001:0DB8:0:0:0:0:0:1'))
        for _, bad in ipairs({ '', '1.2.3', '1.2.3.256', '1::2::3', ':::', '12345::1', 'example.com' }) do
            assert.is_nil(matcher.parse_ip(bad), bad)
        end
    end)
    it('a prefix bit boundary is exact', function()
        local request = { ip = '203.0.113.127' }
        local function in_range(prefix)
            return matcher.matches({ { field = 'ip', op = 'in_cidr', values = { prefix } } }, request)
        end
        assert.is_true(in_range('203.0.113.0/25'))
        assert.is_false(in_range('203.0.113.128/25'))
        assert.is_true(in_range('203.0.112.0/23'))
        assert.is_true(in_range('0.0.0.0/0'))
    end)
end)

describe('R-ACL-01 ordered decision', function()
    local rules = {
        { action = 'ALLOW', conditions = { { field = 'ip', op = 'in_cidr', values = { '10.0.0.0/8' } } } },
        { action = 'DENY', conditions = { { field = 'uri_path', op = 'prefix', values = { '/admin' } } } },
    }
    it('the first match decides, even when a later rule disagrees', function()
        local action, index = matcher.decide(rules, 'ALLOW', { ip = '10.1.2.3', uri_path = '/admin' })
        assert.are.equal('ALLOW', action)
        assert.are.equal(1, index)
        action, index = matcher.decide(rules, 'ALLOW', { ip = '8.8.8.8', uri_path = '/admin/x' })
        assert.are.equal('DENY', action)
        assert.are.equal(2, index)
    end)
    it('uses the default action when nothing matches', function()
        for _, default in ipairs({ 'ALLOW', 'DENY' }) do
            local action, index = matcher.decide(rules, default, { ip = '8.8.8.8', uri_path = '/' })
            assert.are.equal(default, action)
            assert.are.equal(0, index)
        end
    end)
end)
