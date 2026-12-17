-- M7-04: TLS handshake protection.
local guard = require('cdn.tls_guard')
local firewall = require('cdn.cc.firewall')

local function dict()
    local data = {}
    return { incr = function(_, key, by, init) data[key] = (data[key] or init) + by; return data[key] end }
end

local function fw(extra)
    local value = { enabled = true, tls_handshake_limit = 3, whitelist = {}, blacklist = {} }
    for k, v in pairs(extra or {}) do value[k] = v end
    return firewall.config({ firewall = { cc = value } })
end

describe('M7-04 TLS handshake protection', function()
    it('R-CC-02 allows up to the limit per second and drops the rest', function()
        local d, config = dict(), fw()
        for _ = 1, 3 do assert.is_true(guard.allow(d, config, '203.0.113.9', '203.0.113.9', 100)) end
        assert.is_false(guard.allow(d, config, '203.0.113.9', '203.0.113.9', 100))
        assert.is_true(guard.allow(d, config, '203.0.113.9', '203.0.113.9', 101), 'the next second starts again')
        assert.is_true(guard.allow(d, config, '198.51.100.1', '198.51.100.1', 100), 'other clients are not affected')
    end)

    it('does nothing without a limit, without settings, or with the master switch off', function()
        local d = dict()
        for _ = 1, 10 do
            assert.is_true(guard.allow(d, fw({ tls_handshake_limit = 0 }), '203.0.113.9', 'k', 1))
            assert.is_true(guard.allow(d, nil, '203.0.113.9', 'k', 1))
            assert.is_true(guard.allow(d, fw({ enabled = false }), '203.0.113.9', 'k', 1))
        end
    end)

    it('never limits the global whitelist and never serves the global blacklist', function()
        local d = dict()
        local config = fw({
            tls_handshake_limit = 1, whitelist = { '198.51.100.0/24' }, blacklist = { '203.0.113.0/24' },
        })
        for _ = 1, 5 do assert.is_true(guard.allow(d, config, '198.51.100.7', 'w', 1)) end
        assert.is_false(guard.allow(d, config, '203.0.113.7', 'b', 1))
    end)

    it('reads the raw address of the connection; IPv6 is counted by its /64', function()
        assert.are.same({ '203.0.113.9', '203.0.113.9' }, { guard.text('\203\0\113\9') })
        local v6 = '\32\1\13\184\0\1\0\2\0\0\0\0\0\0\0\1'
        assert.are.same({ '2001:db8:1:2:0:0:0:1', '2001:db8:1:2' }, { guard.text(v6) })
        assert.is_nil(guard.text('abc'))
        assert.is_nil(guard.text(nil))
    end)
end)
