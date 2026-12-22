-- M8 / R-CC-02 / R-CC-06: every TLS handshake records its fingerprint; the flood guard runs only
-- when a limit is configured, and a runtime without the accessor never drops a handshake.
describe('M8 ClientHello phase', function()
    local previous, guarded
    local function run(capture, limit)
        guarded = 0
        _G.ngx = { ctx = {} }
        package.loaded['cdn.fingerprint'] = { capture = capture }
        package.loaded['cdn.tls_guard'] = { hello = function() guarded = guarded + 1 end }
        package.loaded['cdn.tls_hello'] = nil
        require('cdn.tls_hello').hello(limit)
        return ngx.ctx.cdn_tls_fingerprint
    end
    before_each(function() previous = _G.ngx end)
    after_each(function()
        _G.ngx = previous
        for _, name in ipairs({ 'fingerprint', 'tls_guard', 'tls_hello' }) do package.loaded['cdn.' .. name] = nil end
    end)

    it('keeps the fingerprint for the requests of the connection', function()
        assert.are.equal('hash', run(function() return '771,4865,,,', 'hash' end, false))
        assert.are.equal(0, guarded)
    end)

    it('runs the handshake limit when the settings ask for it', function()
        run(function() return 'raw', 'hash' end, true)
        assert.are.equal(1, guarded)
    end)

    it('goes on without a fingerprint when it cannot be read', function()
        assert.is_nil(run(function() return nil, 'ClientHello read failed' end, true))
        assert.is_nil(run(function() error('missing symbol') end, true))
        assert.are.equal(1, guarded)
    end)
end)
