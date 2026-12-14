require('test.unit.lua_json')
local rules = require('cdn.site_rules')
local schema = require('cdn.l2_schema')

local function id(value) return type(value) == 'string' and value:match('^[1-9]%d*$') ~= nil end
local function hostname(value) return type(value) == 'string' and value:match('^[a-z0-9.-]+$') ~= nil end
local function plain(subject, pattern) return subject:find(pattern) ~= nil end

local function advanced()
    return { websocket = true, hotlink = { mode = 'ALLOW', domains = { '*.b.test.invalid' }, allow_empty = true },
        redirects = { { host = 'old.test.invalid', pattern = '^/old/', target = 'https://new.test.invalid/', code = 301,
            keep_path = true } },
        request_headers = { { name = 'X-Real-IP', value = '$client_ip' } },
        response_headers = { { name = 'X-Served-By', value = 'cdn-go' } },
        error_pages = { { code = '404', html = '<p>TEST ONLY</p>' } } }
end

local function bundle(a)
    return {
        node = { id = '7', type = 'L1', area_id = '1', l2_policy = {
            context = { area_id = '1', is_overseas = false, labels = {} }, trusted_l1 = {}, trusted_ca_pem = '' } },
        streams = {}, certificates = {},
        sites = { { id = '5', http_ports = { 80 }, https_ports = {}, l2_config_id = '', certificate_id = '',
            cache = { rules = {} }, advanced = a, origin = { address = '192.0.2.20', protocol = 'HTTP',
                http_port = 80, https_port = 443, host_mode = 'REQUEST_HOST', fixed_host = '' } } },
    }
end

describe('M6-03 R2 site advanced runtime', function()
    it('redirects on the first matching host and path, keeping the path when asked', function()
        local request = { host = 'old.test.invalid', port = 80, path = '/old/a.png', request_uri = '/old/a.png?x=1' }
        local target, code = rules.redirect(advanced().redirects, request, plain)
        assert.are.equal('https://new.test.invalid/old/a.png?x=1', target)
        assert.are.equal(301, code)
        request.path = '/new/a.png'
        assert.is_nil(rules.redirect(advanced().redirects, request, plain))
        local by_port = { { host = 'old.test.invalid:8080', pattern = '', target = 'http://x.test.invalid/p',
            code = 302, keep_path = false } }
        assert.is_nil(rules.redirect(by_port,
            { host = 'old.test.invalid', port = 80, path = '/', request_uri = '/' }, plain))
        assert.are.equal('http://x.test.invalid/p', rules.redirect(by_port,
            { host = 'old.test.invalid', port = 8080, path = '/', request_uri = '/' }, plain))
    end)

    it('applies hotlink allow and deny lists with the empty-Referer switch', function()
        local hosts = { 'site.test.invalid' }
        local allow = advanced().hotlink
        assert.is_true(rules.hotlink_allowed(allow, hosts, nil))
        assert.is_true(rules.hotlink_allowed(allow, hosts, 'https://img.b.test.invalid/page'))
        assert.is_true(rules.hotlink_allowed(allow, hosts, 'http://site.test.invalid:8080/'))
        assert.is_false(rules.hotlink_allowed(allow, hosts, 'https://b.test.invalid/'))
        assert.is_false(rules.hotlink_allowed(allow, hosts, 'https://evil.test.invalid/'))
        assert.is_false(rules.hotlink_allowed(allow, hosts, 'not a url'))
        allow.allow_empty = false
        assert.is_false(rules.hotlink_allowed(allow, hosts, ''))
        local deny = { mode = 'DENY', domains = { 'evil.test.invalid' }, allow_empty = true }
        assert.is_false(rules.hotlink_allowed(deny, hosts, 'https://EVIL.test.invalid/x'))
        assert.is_true(rules.hotlink_allowed(deny, hosts, 'https://good.test.invalid/x'))
        assert.is_true(rules.hotlink_allowed(nil, hosts, 'https://evil.test.invalid/x'))
    end)

    it('expands only the request header variables and detects WebSocket upgrades', function()
        assert.are.equal('203.0.113.9 https $other', rules.expand('$client_ip $scheme $other',
            { client_ip = '203.0.113.9', scheme = 'https' }))
        assert.is_true(rules.websocket(advanced(), 'WebSocket'))
        assert.is_false(rules.websocket(advanced(), nil))
        assert.is_false(rules.websocket({ websocket = false }, 'websocket'))
        assert.is_false(rules.websocket(nil, 'websocket'))
    end)

    it('selects the 404 and 50x pages', function()
        local a = advanced()
        a.error_pages[2] = { code = '50x', html = '<p>down</p>' }
        assert.are.equal('<p>TEST ONLY</p>', rules.error_page(a, 404))
        assert.are.equal('<p>down</p>', rules.error_page(a, 502))
        assert.is_nil(rules.error_page(a, 403))
        assert.is_nil(rules.error_page(nil, 404))
    end)

    it('validates the advanced block shape in the node contract', function()
        schema.validate(bundle(nil), id, hostname)
        schema.validate(bundle(advanced()), id, hostname)
        for _, mutate in ipairs({
            function(a) a.extra = true end,
            function(a) a.redirects[1].code = 307 end,
            function(a) a.redirects[1].target = 'javascript:alert(1)' end,
            function(a) a.request_headers[1].name = 'X-CDN-L1' end,
            function(a) a.response_headers[1].value = 'a\r\nb' end,
            function(a) a.hotlink.mode = 'MAYBE' end,
            function(a) a.error_pages[1].code = '403' end,
            function(a) a.websocket = 'yes' end,
        }) do
            local a = advanced()
            mutate(a)
            assert.has_error(function() schema.validate(bundle(a), id, hostname) end)
        end
    end)

    -- M6-03 A3 / §9.9 跨域、请求与传输.
    it('answers CORS only for admitted origins', function()
        local policy = { origins = { 'https://app.test.invalid' }, methods = { 'GET', 'POST' },
            headers = { 'Content-Type' }, credentials = true, max_age = 600 }
        assert.is_nil(rules.cors_headers(policy, 'https://evil.test.invalid', true))
        assert.is_nil(rules.cors_headers(policy, nil, false))
        local simple = rules.cors_headers(policy, 'https://APP.test.invalid', false)
        assert.equals('https://APP.test.invalid', simple['Access-Control-Allow-Origin'])
        assert.equals('Origin', simple['Vary'])
        assert.equals('true', simple['Access-Control-Allow-Credentials'])
        assert.is_nil(simple['Access-Control-Allow-Methods'])
        local preflight = rules.cors_headers(policy, 'https://app.test.invalid', true)
        assert.equals('GET, POST', preflight['Access-Control-Allow-Methods'])
        assert.equals('Content-Type', preflight['Access-Control-Allow-Headers'])
        assert.equals('600', preflight['Access-Control-Max-Age'])
        local any = rules.cors_headers({ origins = { '*' }, methods = { 'GET' }, headers = {},
            credentials = false, max_age = 0 }, 'https://x.test.invalid', true)
        assert.equals('*', any['Access-Control-Allow-Origin'])
        assert.is_nil(any['Vary'])
        assert.is_nil(any['Access-Control-Max-Age'])
    end)

    it('validates the transfer options in the node contract', function()
        local function transfer()
            local a = advanced()
            a.gzip = { types = { 'text/css', 'application/json' } }
            a.upload_limit_mb = 100
            a.cors = { origins = { 'https://app.test.invalid' }, methods = { 'GET' }, headers = {},
                credentials = true, max_age = 600 }
            return a
        end
        schema.validate(bundle(transfer()), id, hostname)
        for _, mutate in ipairs({
            function(a) a.gzip.types = {} end,
            function(a) a.gzip.types = { 'text/css;' } end,
            function(a) a.upload_limit_mb = 0 end,
            function(a) a.upload_limit_mb = 10241 end,
            function(a) a.cors.origins = { '*' } end,
            function(a) a.cors.methods = { 'TRACE' } end,
            function(a) a.cors.max_age = -1 end,
            function(a) a.cors.extra = true end,
        }) do
            local a = transfer()
            mutate(a)
            assert.has_error(function() schema.validate(bundle(a), id, hostname) end)
        end
    end)
end)
