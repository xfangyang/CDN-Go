-- R-SITE-05 / M3-04: Host and SNI must identify the same site.
describe('M3-04 default rejection and routing boundary', function()
    local previous, router, printed
    before_each(function()
        previous = _G.ngx
        package.loaded['cdn.router'] = nil
        package.loaded['cdn.policy'] = { version = '8', digest = 'test-only-digest', page = '域名未配置' }
        printed = ''
        _G.ngx = {
            var = { host = 'a.test.invalid', http_host = 'a.test.invalid', scheme = 'http' },
            header = {},
            print = function(value) printed = printed .. value end,
            exit = function(code) return code end,
        }
        router = require('cdn.router')
    end)
    after_each(function()
        _G.ngx = previous
        package.loaded['cdn.router'], package.loaded['cdn.policy'] = nil, nil
    end)
    it('R-SITE-12 maps the first disable reason to its page', function()
        assert.is_nil(router.disable_page({}))
        assert.are.equal('package_expired', router.disable_page({ 'PACKAGE_EXPIRED', 'ARREARS' }))
        assert.are.equal('traffic_exhausted', router.disable_page({ 'TRAFFIC_EXHAUSTED' }))
        for _, reason in ipairs({ 'ADMIN_LOCK', 'ARREARS', 'USER' }) do
            assert.are.equal('site_locked', router.disable_page({ reason }))
        end
    end)
    it('accepts a declared HTTP host and rejects unknown hosts', function()
        assert.is_true(router.matches({ ['a.test.invalid'] = true }))
        assert.is_false(router.matches({ ['b.test.invalid'] = true }))
    end)
    it('requires a matching TLS SNI, including after Host-based server selection', function()
        _G.ngx.var.scheme = 'https'
        for _, sni in ipairs({ '', 'b.test.invalid' }) do
            _G.ngx.var.ssl_server_name = sni
            assert.is_false(router.matches({ ['a.test.invalid'] = true }))
        end
        _G.ngx.var.ssl_server_name = nil
        assert.is_false(router.matches({ ['a.test.invalid'] = true }))
        _G.ngx.var.ssl_server_name = 'a.test.invalid'
        assert.is_true(router.matches({ ['a.test.invalid'] = true }))
    end)
    it('returns a versioned default 404 with the configured default HTML', function()
        assert.equal(404, router.reject())
        assert.equal(404, _G.ngx.status)
        assert.equal('域名未配置', printed)
        assert.equal('text/html; charset=utf-8', _G.ngx.header.content_type)
        assert.equal('8', _G.ngx.header['X-CDN-Config-Version'])
        assert.equal('test-only-digest', _G.ngx.header['X-CDN-Config-SHA256'])
    end)
    it('normalizes case/port and never substitutes SNI or request-line authority for a missing Host', function()
        _G.ngx.var.scheme = 'https'
        _G.ngx.var.http_host = 'A.TEST.INVALID:443'
        _G.ngx.var.ssl_server_name = 'A.TEST.INVALID'
        assert.is_true(router.matches({ ['a.test.invalid'] = true }))
        _G.ngx.var.http_host = nil
        assert.is_false(router.matches({ ['a.test.invalid'] = true }))
        _G.ngx.var.http_host = 'b.test.invalid'
        assert.is_false(router.matches({ ['a.test.invalid'] = true }))
    end)
end)
