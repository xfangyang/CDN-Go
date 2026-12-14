require('test.unit.lua_json')
local schema = require('cdn.l2_schema')

local function id(value) return type(value) == 'string' and value:match('^[1-9]%d*$') ~= nil end
local function hostname(value) return type(value) == 'string' and value:match('^[a-z0-9.-]+$') ~= nil end

local function bundle(https)
    return {
        node = { id = '7', type = 'L1', area_id = '1', l2_policy = {
            context = { area_id = '1', is_overseas = false, labels = {} }, trusted_l1 = {}, trusted_ca_pem = '' } },
        streams = {},
        certificates = { { id = '1', certificate_pem = 'TEST ONLY', private_key_pem = 'TEST ONLY' } },
        sites = { { id = '5', http_ports = { 80 }, https_ports = { 443 }, l2_config_id = '', certificate_id = '1',
            cache = { rules = {} }, https = https, origin = { address = '192.0.2.20', protocol = 'HTTP',
                http_port = 80, https_port = 443, host_mode = 'REQUEST_HOST', fixed_host = '' } } },
    }
end

describe('M6-slice S6 HTTPS options runtime contract', function()
    it('accepts the HTTPS tab subset', function()
        schema.validate(bundle(nil), id, hostname)
        schema.validate(bundle({ force_https = true, redirect_port = 443, hsts = true, http2 = true }), id, hostname)
        schema.validate(bundle({ force_https = false, redirect_port = 0, hsts = false, http2 = true }), id, hostname)
        -- M6-03 A3: HTTP/3 is an optional boolean.
        schema.validate(bundle({ force_https = false, redirect_port = 0, hsts = false, http2 = true, http3 = true }),
            id, hostname)
        schema.validate(bundle({ force_https = false, redirect_port = 0, hsts = false, http2 = true,
            ssl_protocols = { 'TLSv1', 'TLSv1.3' }, ssl_ciphers = 'DEFAULT:@SECLEVEL=0', ocsp_stapling = true }),
            id, hostname)
    end)
    it('rejects unknown fields and redirect ports outside the site', function()
        for _, value in ipairs({
            { force_https = true, redirect_port = 8443, hsts = false, http2 = false },
            { force_https = false, redirect_port = 443, hsts = false, http2 = false },
            { force_https = false, redirect_port = 0, hsts = false, http2 = false, http3 = 'yes' },
            { force_https = false, redirect_port = 0, hsts = false, http2 = false, http4 = true },
            { force_https = false, redirect_port = 0, hsts = false, http2 = false, ssl_protocols = { 'SSLv3' } },
            { force_https = false, redirect_port = 0, hsts = false, http2 = false, ssl_ciphers = 'a;b' },
        }) do
            assert.has_error(function() schema.validate(bundle(value), id, hostname) end)
        end
    end)
end)
