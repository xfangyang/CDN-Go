require('test.unit.lua_json')
local schema = require('cdn.l2_schema')

local function id(value) return type(value) == 'string' and value:match('^[1-9]%d*$') ~= nil end
local function hostname(value) return type(value) == 'string' and value:match('^[a-z0-9.-]+$') ~= nil end

local function bundle(origin)
    return {
        node = { id = '7', type = 'L1', area_id = '1', l2_policy = {
            context = { area_id = '1', is_overseas = false, labels = {} }, trusted_l1 = {}, trusted_ca_pem = '' } },
        streams = {}, certificates = {},
        sites = { { id = '5', https_ports = {}, l2_config_id = '', certificate_id = '',
            cache = { rules = {} }, origin = origin } },
    }
end
local function origin(servers, method)
    return { address = '192.0.2.20', protocol = 'HTTP', http_port = 80, https_port = 443,
        host_mode = 'REQUEST_HOST', fixed_host = '', servers = servers, load_method = method }
end

describe('M6-slice S4 origin pool runtime contract', function()
    it('keeps the M4 single address and accepts weighted pools', function()
        schema.validate(bundle(origin(nil, nil)), id, hostname)
        schema.validate(bundle(origin({ { address = '192.0.2.20', weight = 3, backup = false },
            { address = '192.0.2.21', weight = 1, backup = true } }, 'ROUND_ROBIN')), id, hostname)
        schema.validate(bundle(origin({ { address = '192.0.2.20', weight = 1, backup = false },
            { address = '192.0.2.21', weight = 1, backup = false } }, 'IP_HASH')), id, hostname)
    end)
    it('rejects unknown fields, bad weights, ip_hash backups and a wrong primary', function()
        local cases = {
            origin({ { address = '192.0.2.20', weight = 1, backup = false, extra = 1 } }, 'ROUND_ROBIN'),
            origin({ { address = '192.0.2.20', weight = 0, backup = false } }, 'ROUND_ROBIN'),
            origin({ { address = '192.0.2.20', weight = 1, backup = false },
                { address = '192.0.2.21', weight = 1, backup = true } }, 'IP_HASH'),
            origin({ { address = '192.0.2.21', weight = 1, backup = false } }, 'ROUND_ROBIN'),
            origin({ { address = '192.0.2.20', weight = 1, backup = false } }, 'FASTEST'),
            origin({ { address = '192.0.2.20', weight = 1, backup = false },
                { address = '192.0.2.21', weight = 1, backup = true } }, 'URL_HASH'),
            origin(nil, 'ROUND_ROBIN'),
        }
        for _, value in ipairs(cases) do
            assert.has_error(function() schema.validate(bundle(value), id, hostname) end)
        end
    end)
end)
