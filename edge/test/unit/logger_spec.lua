-- M8 / §11.2 / R-STAT-06: the figures the header phase hands to the access, stream and WAF logs.
require('test.unit.lua_json')

local previous, logger

local function install(ctx, subsystem)
    _G.ngx = {
        var = { remote_addr = '203.0.113.9', request_uri = '/p?token=abc' }, ctx = ctx,
        config = { subsystem = subsystem or 'http' }, resp = { get_headers = function() return {} end },
        unescape_uri = function(v) return v end,
    }
    package.loaded['cdn.policy'] = { version = '12', value = { node = { id = '3', type = 'L1' } } }
    package.loaded['cdn.geo'] = { attach = function() return { country = 'CN', province = '广东省' } end }
    package.loaded['cdn.logger'] = nil
    logger = require('cdn.logger')
end

describe('M8 request facts in the logs', function()
    before_each(function() previous = _G.ngx end)
    after_each(function()
        _G.ngx = previous
        package.loaded['cdn.policy'], package.loaded['cdn.geo'], package.loaded['cdn.logger'] = nil, nil, nil
    end)

    it('writes the region, the layer and the TLS fingerprint, with 未知 for what is not known', function()
        install({ cdn_tls_fingerprint = 'abc123' })
        logger.headers()
        assert.are.equal('CN', ngx.var.cdn_country)
        assert.are.equal('广东省', ngx.var.cdn_province)
        assert.are.equal('未知', ngx.var.cdn_city)
        assert.are.equal('未知', ngx.var.cdn_isp)
        assert.are.equal('L1', ngx.var.cdn_layer)
        assert.are.equal('abc123', ngx.var.cdn_tls_fingerprint)
        assert.is_nil(ngx.var.cdn_waf_log)
    end)

    it('writes one WAF line per request, preferring the hit that blocked it', function()
        install({ cdn_waf = {
            { module = 'xss', attack = 'xss', location = 'arg:q', snippet = '<script>', action = 'observe' },
            { module = '常用规则', library_id = '4', kind = 'library', attack = 'rule', location = 'r2',
                snippet = '禁止访问', action = 'block', rule = 'r2' },
        } })
        logger.headers()
        assert.are.equal('1', ngx.var.cdn_waf_log)
        assert.are.equal('block', ngx.var.cdn_waf_action)
        assert.are.equal('常用规则', ngx.var.cdn_waf_module)
        assert.are.equal('4', ngx.var.cdn_waf_library_id)
        assert.are.equal('r2', ngx.var.cdn_waf_rule_id)
        assert.are.equal('禁止访问', ngx.var.cdn_waf_snippet)
    end)

    it('never keeps what a secret field matched', function()
        install({ cdn_waf = { { module = 'sqli', attack = 'sqli', location = 'arg:password',
            snippet = "' or 1=1", action = 'observe' } } })
        logger.headers()
        assert.are.equal('observe', ngx.var.cdn_waf_action)
        assert.are.equal('[REDACTED]', ngx.var.cdn_waf_snippet)
        assert.are.equal('', ngx.var.cdn_waf_library_id)
        local hit = { module = 'xss', attack = 'xss', location = 'arg:key', snippet = 'v', action = 'block' }
        install({ cdn_waf = { hit } })
        logger.headers()
        assert.are.equal('[REDACTED]', ngx.var.cdn_waf_snippet)
    end)

    it('records the region of a stream client too', function()
        install({}, 'stream')
        logger.stream({ id = '5', user_id = '2' })
        assert.are.equal('CN', ngx.var.cdn_country)
        assert.are.equal('5', ngx.var.cdn_stream_id)
    end)
end)
