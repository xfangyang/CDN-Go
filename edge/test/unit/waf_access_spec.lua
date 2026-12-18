-- M7-08 / R-WAF-01 / R-WAF-04: the Nginx glue of the WAF with a fake ngx, and the order it runs in
-- after ACL and CC.
require('test.unit.lua_json')

local previous, out, access, cc_access

local PAGE = '<html>WAF {{request_id}}</html>'

local function install(options)
    options = options or {}
    out = { header = {}, printed = '', status = nil, exit = nil }
    _G.ngx = {
        var = { request_uri = options.uri or '/p?id=1', request_id = 'req-7f3a', content_type = options.content_type,
            content_length = options.content_length, host = 'www.example.com', uri = '/p' },
        ctx = {}, header = out.header,
        req = {
            get_method = function() return options.method or 'GET' end,
            get_headers = function() return options.headers or {} end,
            read_body = function() end,
            get_body_data = function() return options.body end,
            get_body_file = function() return options.body_file end,
        },
        print = function(text) out.printed = out.printed .. text end,
        exit = function(code) out.exit = code; return code end,
        status = 0,
        config = { subsystem = 'http' },
        now = function() return 1000 end,
        shared = {}, re = { find = function(subject, pattern) return subject:find(pattern) end },
    }
    local value = { firewall = options.firewall, sites = { { id = '7', waf = { enabled = true } } } }
    package.loaded['cdn.policy'] = { value = value, pages = { waf = PAGE, ['403'] = '<p>403 {{request_id}}</p>' },
        version = '12', digest = 'abc' }
    package.loaded['cdn.waf.access'] = nil
    package.loaded['cdn.cc.access'] = nil
    package.loaded['cdn.error_page'] = nil
    package.loaded['cdn.waf.libinjection'] = options.libinjection or {
        load = function() return { sqli = function(v) return v:find("' or '1'='1", 1, true) ~= nil end, xss = function() return false end } end,
    }
    access = require('cdn.waf.access')
    cc_access = require('cdn.cc.access')
    if options.prepare ~= false then access.prepare(value, options.runtime_home or '/opt/runtime') end
    return value
end

local function site(waf, extra)
    local value = { id = '7', hosts = { 'www.example.com' }, waf = waf }
    for k, v in pairs(extra or {}) do value[k] = v end
    return value
end

describe('M7-08 WAF access', function()
    before_each(function() previous = _G.ngx end)
    after_each(function()
        _G.ngx = previous
        for _, name in ipairs({ 'cdn.policy', 'cdn.waf.access', 'cdn.cc.access', 'cdn.error_page', 'cdn.waf.libinjection' }) do
            package.loaded[name] = nil
        end
    end)

    it('R-WAF-04 answers a blocked request with 403 and the WAF page that shows the request ID', function()
        install({ uri = "/p?id=1'%20or%20'1'='1" })
        assert.is_true(access.run(site({ enabled = true })))
        assert.are.equal(403, ngx.status)
        assert.are.equal(403, out.exit)
        assert.are.equal('<html>WAF req-7f3a</html>', out.printed)
        assert.are.equal('WAF', ngx.ctx.cdn_blocked_by)
        assert.is_false(ngx.ctx.cdn_billable)
        assert.are.equal('sqli', ngx.ctx.cdn_waf[1].module)
        assert.are.equal('text/html; charset=utf-8', out.header.content_type)
    end)

    it('escapes the request ID in the page', function()
        install({ uri = "/p?id=1'%20or%20'1'='1" })
        ngx.var.request_id = '<b>x</b>'
        assert.is_true(access.run(site({ enabled = true })))
        assert.are.equal('<html>WAF &lt;b&gt;x&lt;/b&gt;</html>', out.printed)
    end)

    it('lets a clean request through and leaves a site without WAF alone', function()
        install()
        assert.is_false(access.run(site({ enabled = true })))
        assert.is_nil(out.exit)
        install({ uri = "/p?id=1'%20or%20'1'='1" })
        assert.is_false(access.run(site(nil)))
        assert.is_false(access.run(site({ enabled = false })))
        assert.is_nil(out.exit)
    end)

    it('R-WAF-03 an observed hit is kept for the log and the request goes on', function()
        install({ uri = "/p?id=1'%20or%20'1'='1" })
        assert.is_false(access.run(site({ enabled = true, modules = { sqli = 'observe' } })))
        assert.are.equal('observe', ngx.ctx.cdn_waf[1].action)
        assert.is_nil(ngx.ctx.cdn_blocked_by)
        assert.is_nil(out.exit)
    end)

    it('the global switch of the firewall turns the WAF off for every site', function()
        install({ uri = "/p?id=1'%20or%20'1'='1", firewall = { waf = { enabled = false } } })
        assert.is_false(access.run(site({ enabled = true })))
        install({ uri = "/p?id=1'%20or%20'1'='1", firewall = { waf = { enabled = true } } })
        assert.is_true(access.run(site({ enabled = true })))
    end)

    it('the limits of the firewall apply', function()
        install({ uri = '/p?a=1&b=2&c=3', firewall = { waf = { enabled = true, limits = { request_checks = 2 } } } })
        assert.is_true(access.run(site({ enabled = true })))
        assert.are.equal('limits', ngx.ctx.cdn_waf[#ngx.ctx.cdn_waf].module)
        assert.are.equal('WAF', ngx.ctx.cdn_blocked_by)
    end)

    it('reads a body from memory and from the file Nginx wrote', function()
        install({ method = 'POST', uri = '/p', content_type = 'text/plain', content_length = '13', body = "x' or '1'='1" })
        assert.is_true(access.run(site({ enabled = true })))
        local path = os.tmpname()
        local file = assert(io.open(path, 'wb'))
        file:write("y' or '1'='1")
        file:close()
        install({ method = 'POST', uri = '/p', content_type = 'text/plain', content_length = '13', body_file = path })
        local blocked = access.run(site({ enabled = true }))
        os.remove(path)
        assert.is_true(blocked)
        install({ method = 'POST', uri = '/p', content_type = 'text/plain', content_length = '13', body_file = '/nonexistent/body' })
        assert.is_true(access.run(site({ enabled = true })))
        assert.are.equal('scan_bytes', ngx.ctx.cdn_waf[1].reason)
    end)

    describe('order, R-WAF-01', function()
        local acl_deny = { default_action = 'DENY', rules = {} }

        it('ACL and the lists decide before the WAF looks at anything', function()
            install({ uri = "/p?id=1'%20or%20'1'='1" })
            assert.is_true(cc_access.run(site({ enabled = true }, { acl = acl_deny }), { ip = '203.0.113.9' }))
            assert.are.equal('ACL', ngx.ctx.cdn_blocked_by)
            assert.is_nil(ngx.ctx.cdn_waf)
        end)

        it('a request that ACL and CC let through is then judged by the WAF', function()
            install({ uri = "/p?id=1'%20or%20'1'='1" })
            assert.is_true(cc_access.run(site({ enabled = true }), { ip = '203.0.113.9' }))
            assert.are.equal('WAF', ngx.ctx.cdn_blocked_by)
        end)

        it('an address CC lets through without a challenge is still inspected', function()
            install({ uri = "/p?id=1'%20or%20'1'='1", firewall = { cc = {
                enabled = true, ban_seconds = 600, whitelist_seconds = 3600, auto_ipset_threshold = 0,
                tls_handshake_limit = 0, block_mode = 'PAGE', whitelist = { '203.0.113.9' }, blacklist = {} } } })
            local value = site({ enabled = true }, { cc = {
                key = 'test-only-key-0123456789abcdef-xyz', digest = 'd1', whitelist_seconds = 3600,
                group = { rules = {} } } })
            assert.is_true(cc_access.run(value, { ip = '203.0.113.9' }))
            assert.are.equal('WAF', ngx.ctx.cdn_blocked_by)
        end)
    end)

    describe('prepare', function()
        local function value_with(waf) return { sites = { { id = '1', waf = waf } } } end

        it('loads libinjection from the runtime when a site needs SQL injection or XSS detection', function()
            local loaded
            install({ prepare = false, libinjection = { load = function(path)
                loaded = path
                return { sqli = function() return false end, xss = function() return false end }
            end } })
            access.prepare(value_with({ enabled = true }), '/opt/cdn-openresty')
            assert.are.equal('/opt/cdn-openresty/lib/libinjection.so.4', loaded)
        end)

        it('does not load it when no site needs it', function()
            local loaded = false
            install({ prepare = false, libinjection = { load = function() loaded = true end } })
            access.prepare(value_with({ enabled = true, modules = { sqli = 'disabled', xss = 'disabled' } }), '/opt/x')
            access.prepare(value_with(nil), '/opt/x')
            assert.is_false(loaded)
        end)

        it('refuses the configuration when the library cannot be loaded or the runtime is unknown', function()
            install({ prepare = false, libinjection = { load = function() return nil, 'libinjection load failed: no such file' end } })
            assert.has_error(function() access.prepare(value_with({ enabled = true }), '/opt/x') end,
                'libinjection load failed: no such file')
            assert.has_error(function() access.prepare(value_with({ enabled = true }), nil) end, 'WAF_RUNTIME_UNKNOWN')
        end)
    end)

    describe('policy schema', function()
        local schema = require('cdn.cc.schema')

        it('accepts a valid site and firewall section and refuses a bad one', function()
            assert.has_no.errors(function() schema.site({ waf = { enabled = true, modules = { sqli = 'observe' } } }) end)
            assert.has_error(function() schema.site({ waf = { enabled = true, modules = { sqli = 'maybe' } } }) end, 'WAF_MODE_INVALID')
            assert.has_no.errors(function() schema.firewall({ waf = { enabled = true, limits = { scan_bytes = 1024 } } }) end)
            assert.has_error(function() schema.firewall({ waf = { enabled = true, limits = { scan_bytes = -1 } } }) end, 'WAF_LIMIT_INVALID')
            assert.has_error(function() schema.firewall({ other = {} }) end, 'FIREWALL_FIELD_UNKNOWN')
        end)
    end)
end)
