require('test.unit.lua_json')
local schema = require('cdn.l2_schema')
local health = require('cdn.health')

local function id(value) return type(value) == 'string' and value:match('^[1-9]%d*$') ~= nil end
local function hostname(value) return type(value) == 'string' and value:match('^[a-z0-9.-]+$') ~= nil end

local function site(protocol, check)
    return { id = '5', hosts = { '*.shop.test' }, http_ports = { 80, 8080 }, https_ports = { 443 },
        l2_config_id = '', certificate_id = '', cache = { rules = {} },
        origin = { address = '192.0.2.20', protocol = protocol, http_port = 80, https_port = 443,
            host_mode = 'REQUEST_HOST', fixed_host = '', health_check = check } }
end
local function bundle(value)
    value.https_ports = {}
    return {
        node = { id = '7', type = 'L1', area_id = '1', l2_policy = {
            context = { area_id = '1', is_overseas = false, labels = {} }, trusted_l1 = {}, trusted_ca_pem = 'x' } },
        streams = {}, certificates = {}, sites = { value },
    }
end

describe('M6-03 A3 origin health check (§9.9 健康检查)', function()
    it('accepts a probe and rejects unsafe paths or codes', function()
        schema.validate(bundle(site('HTTP', { host = '', path = '/health', statuses = { 200, 204 } })), id, hostname)
        for _, check in ipairs({
            { host = '', path = 'health', statuses = { 200 } },
            { host = '', path = '/a b', statuses = { 200 } },
            { host = '', path = '/', statuses = {} },
            { host = '', path = '/', statuses = { 99 } },
            { host = 'a b', path = '/', statuses = { 200 } },
            { host = '', path = '/', statuses = { 200 }, extra = 1 },
        }) do
            assert.has_error(function() schema.validate(bundle(site('HTTP', check)), id, hostname) end)
        end
    end)
    it('probes only the upstreams the proxy uses, with the right scheme and Host', function()
        local check = { host = '', path = '/ping', statuses = { 200 } }
        assert.same({}, health.targets(site('HTTP', nil)))
        local http = health.targets(site('HTTP', check))
        assert.equal(1, #http)
        assert.equal('cdn_origin_5_80', http[1].upstream)
        assert.is_false(http[1].tls)
        assert.equal('GET /ping HTTP/1.0\r\nHost: www.shop.test\r\nUser-Agent: cdn-go-health'
            .. '\r\nConnection: close\r\n\r\n', http[1].request)
        local follow = health.targets(site('FOLLOW_SCHEME', check))
        assert.same({ 80, 443 }, { follow[1].port, follow[2].port })
        assert.is_true(follow[2].tls)
        local ports = health.targets(site('FOLLOW_SCHEME_PORT',
            { host = 'origin.test:8443', path = '/', statuses = { 200 } }))
        assert.same({ 80, 8080, 443 }, { ports[1].port, ports[2].port, ports[3].port })
        assert.equal('origin.test', ports[3].sni)
        assert.truthy(ports[3].request:find('Host: origin.test:8443', 1, true))
    end)
    it('accepts origin tuning and rejects bad timeouts or protocols (M6-03 A3)', function()
        local value = site('HTTP', nil)
        value.origin.connect_timeout, value.origin.read_timeout = 10, 300
        value.origin.keepalive, value.origin.ssl_protocols = true, { 'TLSv1.2', 'TLSv1.3' }
        schema.validate(bundle(value), id, hostname)
        for _, change in ipairs({
            function(o) o.connect_timeout = 76 end,
            function(o) o.read_timeout = 0 end,
            function(o) o.ssl_protocols = { 'SSLv3' } end,
            function(o) o.keepalive = 'yes' end,
        }) do
            local bad = site('HTTP', nil)
            change(bad.origin)
            assert.has_error(function() schema.validate(bundle(bad), id, hostname) end)
        end
    end)
end)
