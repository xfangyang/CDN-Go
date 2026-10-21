require('test.unit.lua_json')
local saved = _G.ngx
local policy = require('cdn.policy')
local pages = require('cdn.error_page')
local redact = require('cdn.redact')
describe('M3-05 typed routing, pages and redaction', function()
    before_each(function()
        package.loaded['cdn.router'] = nil
        package.loaded['cdn.policy'] = policy
        _G.ngx = { var = { host = 'a.test.invalid', http_host = 'a.test.invalid:80', scheme = 'http',
            server_port = '80' }, unescape_uri = function(value) return (value:gsub('%%(%x%x)',
                function(hex) return string.char(tonumber(hex, 16)) end)) end }
        policy.value = { schema_version = 1, node = { id = '1' }, error_pages = {}, streams = {}, sites = {
            { id = '1', user_id = '1', user_package_id = '1', hosts = { '*.test.invalid' },
                http_ports = { 80 }, https_ports = {}, disable_reasons = {} },
            { id = '2', user_id = '2', user_package_id = '2', hosts = { 'a.test.invalid' },
                http_ports = { 80 }, https_ports = { 443 }, disable_reasons = {}, log_options = {} } } }
    end)
    after_each(function() _G.ngx = saved; package.loaded['cdn.router'] = nil end)
    it('uses exact host before wildcard, requires actual port, and excludes nested wildcard labels', function()
        policy.validate(policy.value)
        local router = require('cdn.router')
        assert.equal('2', router.resolve().id)
        _G.ngx.var.server_port = '81'
        assert.is_nil(router.resolve())
        _G.ngx.var.server_port = '80'
        _G.ngx.var.host, _G.ngx.var.http_host = 'x.y.test.invalid', 'x.y.test.invalid'
        assert.is_nil(router.resolve())
        _G.ngx.var.host, _G.ngx.var.http_host = 'b.test.invalid', 'b.test.invalid'
        assert.equal('1', router.resolve().id)
    end)
    it('rejects unsafe policies instead of replacing usable policy state', function()
        local old = policy.value
        old.sites[1].unknown = true
        assert.has_error(function() policy.validate(old) end)
        old.sites[1].unknown = nil
        old.sites[1].hosts = { 'x.-bad.invalid' }
        assert.has_error(function() policy.validate(old) end)
        old.sites[1].hosts = { '*.test.invalid' }
        assert.has_error(function() policy.validate({ schema_version = 9 }) end)
        assert.equal(old, policy.value)
        old.sites[2].log_options.request_body_limit_kib = 65
        assert.has_error(function() policy.validate(old) end)
    end)
    it('loads all defaults, treats empty as fallback and escapes only dynamic HTML', function()
        local html = pages.load('./pages', { ['403'] = '' })
        assert.matches('禁止访问', html['403'])
        html.waf = '<p>{{request_id}}</p>'
        assert.equal('<p>&lt;&amp;&quot;&#39;</p>', pages.render(html, 'waf', [[<&"']]))
        assert.has_error(function() pages.load('./pages', { unknown = 'x' }) end)
    end)
    it('redacts sensitive nested keys and URL parameters before body truncation', function()
        assert.same({ Authorization = '[REDACTED]', nested = { password = '[REDACTED]', ok = 'fine' } },
            redact.value({ Authorization = 'TEST ONLY credential',
                nested = { password = 'TEST ONLY fake', ok = 'fine' } }))
        assert.equal('/x?token=[REDACTED]&ok=2', redact.url('/x?token=TEST_ONLY_FAKE&ok=2'))
        assert.equal('api%5Fkey=[REDACTED]', redact.query('api%5Fkey=TEST_ONLY_FAKE'))
        local body = redact.body('{"password":"TEST_ONLY_FAKE","ok":"text"}', 'application/json', 512)
        assert.is_nil(body:find('TEST_ONLY_FAKE', 1, true))
        assert.matches('REDACTED', body)
        assert.is_nil(redact.body('TEST_ONLY_FAKE', 'application/octet-stream', 512))
    end)
end)
