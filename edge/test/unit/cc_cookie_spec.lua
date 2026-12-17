-- M7-02 / R-CC-03 / R-CC-04: signed cookie, address and settings binding, shared domain.
local crypto = require('cdn.cc.crypto')
crypto.sha256 = require('test.unit.sha256_pure')
local cookie = require('cdn.cc.cookie')
local window = require('cdn.cc.window')

local function cc(overrides)
    local value = { key = 'test-only-key-0123456789abcdef', digest = 'digest-a', whitelist_seconds = 3600 }
    for k, v in pairs(overrides or {}) do value[k] = v end
    return value
end

local function fake_dict()
    local data = {}
    return {
        data = data,
        get = function(_, key) return data[key] end,
        incr = function(_, key, by, init) data[key] = (data[key] or init) + by; return data[key] end,
    }
end

describe('R-CC-03 signed cookie', function()
    local now = 1700000000
    it('is accepted for the client, site and settings it was issued for', function()
        local value, seconds = cookie.issue(cc(), '7', '203.0.113.9', now)
        assert.are.equal(3600, seconds)
        local header = 'a=b; ' .. cookie.NAME .. '=' .. value .. '; c=d'
        assert.is_true(cookie.valid(cc(), '7', '203.0.113.9', header, now + 10))
    end)
    it('is refused for another address, site, or after the settings changed', function()
        local value = cookie.issue(cc(), '7', '203.0.113.9', now)
        local header = cookie.NAME .. '=' .. value
        assert.is_false(cookie.valid(cc(), '7', '203.0.113.10', header, now))
        assert.is_false(cookie.valid(cc(), '8', '203.0.113.9', header, now))
        assert.is_false(cookie.valid(cc({ digest = 'digest-b' }), '7', '203.0.113.9', header, now))
        assert.is_false(cookie.valid(cc({ key = 'another-key-0123456789abcdef0123' }), '7', '203.0.113.9', header, now))
    end)
    it('expires with the whitelist time', function()
        local value = cookie.issue(cc(), '7', '203.0.113.9', now)
        local header = cookie.NAME .. '=' .. value
        assert.is_true(cookie.valid(cc(), '7', '203.0.113.9', header, now + 3599))
        assert.is_false(cookie.valid(cc(), '7', '203.0.113.9', header, now + 3600))
    end)
    it('cannot be extended by editing the expiry', function()
        local value = cookie.issue(cc(), '7', '203.0.113.9', now)
        local forged = value:gsub('^v1%.%d+', 'v1.' .. (now + 999999))
        assert.is_false(cookie.valid(cc(), '7', '203.0.113.9', cookie.NAME .. '=' .. forged, now))
    end)
    it('rejects missing and malformed cookies', function()
        for _, header in ipairs({ '', 'x=1', cookie.NAME .. '=', cookie.NAME .. '=v1.abc.def',
            cookie.NAME .. '=v2.1999999999.abc', cookie.NAME .. '=v1.1999999999.' }) do
            assert.is_false(cookie.valid(cc(), '7', '203.0.113.9', header, now), header)
        end
        assert.is_false(cookie.valid(cc(), '7', '203.0.113.9', nil, now))
    end)
    it('clamps the lifetime to the 600 to 604800 second range', function()
        local _, low = cookie.issue(cc({ whitelist_seconds = 5 }), '7', '1.2.3.4', now)
        local _, high = cookie.issue(cc({ whitelist_seconds = 99999999 }), '7', '1.2.3.4', now)
        assert.are.equal(600, low)
        assert.are.equal(604800, high)
    end)
    it('ties an IPv6 client to its /64 and an IPv4-mapped address to its IPv4 address', function()
        local value = cookie.issue(cc(), '7', '2001:db8:1:2::1', now)
        local header = cookie.NAME .. '=' .. value
        assert.is_true(cookie.valid(cc(), '7', '2001:db8:1:2:aaaa::9', header, now))
        assert.is_false(cookie.valid(cc(), '7', '2001:db8:1:3::1', header, now))
        local mapped = cookie.issue(cc(), '7', '203.0.113.9', now)
        assert.is_true(cookie.valid(cc(), '7', '203.0.113.9', cookie.NAME .. '=' .. mapped, now))
    end)
end)

describe('R-CC-04 shared cookie domain', function()
    local hosts = { 'www.example.com', '*.shop.example.com' }
    it('allows a parent domain of every host', function()
        assert.is_true(cookie.domain_allowed('example.com', hosts))
        assert.is_true(cookie.domain_allowed('www.example.com', { 'www.example.com' }))
    end)
    it('refuses unrelated, bare-label, malformed and empty-host cases', function()
        assert.is_false(cookie.domain_allowed('other.com', hosts))
        assert.is_false(cookie.domain_allowed('shop.example.com', hosts))
        assert.is_false(cookie.domain_allowed('com', hosts))
        assert.is_false(cookie.domain_allowed('.example.com', hosts))
        assert.is_false(cookie.domain_allowed('Example.com', hosts))
        assert.is_false(cookie.domain_allowed('example.com', {}))
        assert.is_false(cookie.domain_allowed('ample.com', hosts))
    end)
    it('sets Domain only when allowed; otherwise the cookie is host-only', function()
        local shared = cookie.header('v', 600, { domain = 'example.com', hosts = hosts, secure = true })
        assert.is_truthy(shared:find('Domain=example.com', 1, true))
        assert.is_truthy(shared:find('Secure', 1, true))
        assert.is_truthy(shared:find('HttpOnly', 1, true))
        local hostonly = cookie.header('v', 600, { domain = 'other.com', hosts = hosts })
        assert.is_nil(hostonly:find('Domain=', 1, true))
        assert.is_nil(cookie.header('v', 600):find('Domain=', 1, true))
    end)
end)

describe('sliding window', function()
    it('counts this window and weighs the previous bucket by its overlap', function()
        local dict = fake_dict()
        for _ = 1, 10 do window.hit(dict, 'k', 10, 100) end -- bucket 10, elapsed 0
        assert.are.equal(10, window.peek(dict, 'k', 10, 100))
        -- Half way through the next bucket, half of the previous one still counts.
        local estimate = window.hit(dict, 'k', 10, 115)
        assert.are.equal(1 + 10 * 0.5, estimate)
        -- Two buckets later nothing of the first remains.
        assert.are.equal(0, window.peek(dict, 'k', 10, 130))
    end)
end)
