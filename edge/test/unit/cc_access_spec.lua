-- M7-02 / R-ACL-01 / R-CC-02 / R-CC-03: the Nginx glue with a fake ngx.
-- Nginx supplies resty.random; the stub gives distinct bytes per call.
require('test.unit.lua_json')
local calls = 0
package.preload['resty.random'] = function()
    return { bytes = function(n)
        calls = calls + 1
        return string.rep(string.char(calls % 256), n)
    end }
end
local crypto = require('cdn.cc.crypto')
crypto.sha256 = require('test.unit.sha256_pure')
local access = require('cdn.cc.access')
local challenge = require('cdn.cc.challenge')
local cookie = require('cdn.cc.cookie')
local schema = require('cdn.cc.schema')

local previous
local out

local function fake_dict()
    local data = {}
    return {
        get = function(_, key) return data[key] end,
        set = function(_, key, value) data[key] = value; return true end,
        delete = function(_, key) data[key] = nil end,
        incr = function(_, key, by, init) data[key] = (data[key] or init) + by; return data[key] end,
        rpush = function(_, key, value)
            data[key] = data[key] or {}
            table.insert(data[key], value)
            return #data[key]
        end,
        lpop = function(_, key) return data[key] and table.remove(data[key], 1) end,
    }
end

local function install(vars, opts)
    opts = opts or {}
    out = { header = {}, printed = '', redirected = nil, exit = nil }
    local dict = opts.dict or fake_dict()
    _G.ngx = {
        var = vars, ctx = {}, header = out.header, shared = { cdn_cc = dict },
        now = function() return opts.now or 1000 end,
        status = 0,
        req = {
            get_method = function() return opts.method or 'GET' end,
            get_headers = function() return opts.headers or {} end,
            read_body = function() end,
            get_post_args = function() return opts.form or {} end,
            get_uri_args = function() return opts.args or {} end,
        },
        re = { find = function(subject, pattern) return subject:find(pattern) end },
        crc32_short = function(text) return #text end,
        md5 = require('test.unit.md5_pure'),
        print = function(text) out.printed = out.printed .. text end,
        exit = function(code) out.exit = code; return code end,
        redirect = function(location, code) out.redirected = { location = location, code = code }; return code end,
    }
    package.loaded['cdn.error_page'] = {
        respond = function(name) out.page = name; out.exit = 403; return 403 end,
    }
    return dict
end

local function site(extra)
    local value = { id = '7', hosts = { 'www.example.com' } }
    for k, v in pairs(extra or {}) do value[k] = v end
    return value
end

local function vars(overrides)
    local value = { host = 'www.example.com', request_uri = '/p?a=1', uri = '/p', scheme = 'http', content_length = '20' }
    for k, v in pairs(overrides or {}) do value[k] = v end
    return value
end

local function js_cc()
    return {
        key = 'test-only-key-0123456789abcdef-xyz', digest = 'd1', whitelist_seconds = 3600,
        group = { rules = { {
            id = 'r1', enabled = true, action = 'BLOCK', match_mode = 'STOP',
            matcher = { conditions = { { field = 'uri_path', op = 'prefix', values = { '/' } } } },
            filter1 = { id = 'f1', type = 'JS', params = { window_seconds = 60, allowed_failures = 1 } },
        } } },
    }
end

describe('ACL access', function()
    before_each(function() previous = _G.ngx end)
    after_each(function() _G.ngx = previous; package.loaded['cdn.error_page'] = nil end)
    local acl = { default_action = 'ALLOW', rules = {
        { action = 'DENY', conditions = { { field = 'ip', op = 'in_cidr', values = { '203.0.113.0/24' } } } },
        { action = 'ALLOW', conditions = { { field = 'uri_path', op = 'prefix', values = { '/' } } } },
    } }
    it('R-ACL-01 a denied client gets the 403 page and is marked as blocked by ACL', function()
        install(vars())
        assert.is_true(access.run(site({ acl = acl }), { ip = '203.0.113.9' }))
        assert.are.equal('403', out.page)
        assert.are.equal('ACL', ngx.ctx.cdn_blocked_by)
    end)
    it('R-ACL-01 other clients continue to the origin', function()
        install(vars())
        assert.is_false(access.run(site({ acl = acl }), { ip = '198.51.100.1' }))
        assert.is_nil(out.page)
    end)
    it('a site with neither ACL nor CC is left alone', function()
        install(vars())
        assert.is_false(access.run(site(), { ip = '203.0.113.9' }))
    end)
    it('a default DENY refuses what no rule allows', function()
        install(vars())
        local closed = { default_action = 'DENY', rules = { acl.rules[1] } }
        assert.is_true(access.run(site({ acl = closed }), { ip = '198.51.100.1' }))
    end)
end)

describe('CC access', function()
    before_each(function() previous = _G.ngx end)
    after_each(function() _G.ngx = previous; package.loaded['cdn.error_page'] = nil end)

    it('R-CC-01 shows the challenge page with no caching and counts the attempt', function()
        install(vars({ http_accept_language = 'zh-CN' }))
        assert.is_true(access.run(site({ cc = js_cc() }), { ip = '203.0.113.9' }))
        assert.are.equal(503, out.exit)
        assert.are.equal('no-store, private', out.header['Cache-Control'])
        assert.is_truthy(out.printed:find('name="token"', 1, true))
        assert.is_truthy(out.printed:find('lang="zh"', 1, true))
        assert.is_false(ngx.ctx.cdn_billable)
    end)
    it('R-CC-03 the verify endpoint sets the cookie and sends the client back; the cookie then passes', function()
        local dict = install(vars())
        local cc = js_cc()
        access.run(site({ cc = cc }), { ip = '203.0.113.9' })
        local token = out.printed:match('name="token" value="([^"]+)"')
        local a, b, c = out.printed:match('var a=(%d+),b=(%d+),c=(%d+);')
        install(vars({ uri = challenge.ENDPOINT, request_uri = challenge.ENDPOINT }), {
            method = 'POST', dict = dict, now = 1002,
            form = { token = token, answer = tostring(tonumber(a) * tonumber(b) + tonumber(c)), back = '/p?a=1' },
        })
        assert.is_true(access.run(site({ cc = cc }), { ip = '203.0.113.9' }))
        assert.are.equal('/p?a=1', out.redirected.location)
        local header = out.header['Set-Cookie']
        assert.is_truthy(header:find('HttpOnly', 1, true))
        local value = header:match(cookie.NAME .. '=([^;]+)')
        install(vars({ http_cookie = cookie.NAME .. '=' .. value }), { dict = dict, now = 1003 })
        assert.is_false(access.run(site({ cc = cc }), { ip = '203.0.113.9' }))
    end)
    it('an image challenge without a prepared pool degrades to a simple one and logs it', function()
        install(vars())
        local warned
        ngx.log = function(_, ...) warned = table.concat({ ... }) end
        ngx.WARN = 'warn'
        local cc = js_cc()
        cc.group.rules[1].filter1.type = 'CAPTCHA'
        assert.is_true(access.run(site({ cc = cc }), { ip = '203.0.113.9' }))
        assert.are.equal(503, out.exit)
        assert.matches('shield', out.printed)
        assert.matches('kind=CAPTCHA', warned)
    end)
    local function signed_cc()
        local value = js_cc()
        value.group.rules[1].matcher.conditions[1].values = { '/video/' }
        value.group.rules[1].filter1 = { id = 'f9', type = 'URL_AUTH', params = { window_seconds = 60, allowed_failures = 1, mode = 'A',
            secret = 'test-only-secret', sign_param = 'sign', time_param = 't', max_skew_seconds = 300 } }
        return value
    end
    it('M7-03 refuses an unsigned URL with a 403', function()
        install(vars({ uri = '/video/movie.mp4' }), { now = 1800000000 })
        assert.is_true(access.run(site({ cc = signed_cc() }), { ip = '203.0.113.9' }))
        assert.are.equal('403', out.page)
        assert.are.equal('CC', ngx.ctx.cdn_blocked_by)
    end)
    it('§9.12 checks the signature of the group a site switched to', function()
        local value = js_cc()
        value.switch = { qps = 0, group = signed_cc().group }
        install(vars({ uri = '/video/movie.mp4' }), { now = 1800000000,
            args = { sign = 'b9fefdea780d2a0f825e1c0b95d785d8', t = '1800000000' } })
        assert.is_false(access.run(site({ cc = value }), { ip = '203.0.113.9' }))
        assert.is_nil(out.page)
    end)
    it('M7-03 lets a correctly signed URL through', function()
        install(vars({ uri = '/video/movie.mp4' }), { now = 1800000000,
            args = { sign = 'b9fefdea780d2a0f825e1c0b95d785d8', t = '1800000000' } })
        -- md5('test-only-secret' .. '/video/movie.mp4' .. '1800000000')
        local result = access.run(site({ cc = signed_cc() }), { ip = '203.0.113.9' })
        assert.is_false(result)
        assert.is_nil(out.page)
    end)
    it('a wrong answer still redirects back, without a cookie, to a safe target', function()
        local dict = install(vars())
        local cc = js_cc()
        install(vars({ uri = challenge.ENDPOINT }), {
            method = 'POST', dict = dict, form = { token = 'bad', answer = 'x', back = '//evil.example/x' },
        })
        assert.is_true(access.run(site({ cc = cc }), { ip = '203.0.113.9' }))
        assert.are.equal('/', out.redirected.location)
        assert.is_nil(out.header['Set-Cookie'])
    end)
    it('the verify endpoint accepts only POST and small bodies', function()
        local cc = js_cc()
        install(vars({ uri = challenge.ENDPOINT }), { method = 'GET' })
        access.run(site({ cc = cc }), { ip = '203.0.113.9' })
        assert.are.equal(405, out.exit)
        install(vars({ uri = challenge.ENDPOINT, content_length = '99999' }), { method = 'POST' })
        access.run(site({ cc = cc }), { ip = '203.0.113.9' })
        assert.are.equal(413, out.exit)
    end)
    it('R-CC-02 a block answers with the ban page, or drops the connection in DROP mode', function()
        local cc = js_cc()
        local dict = fake_dict()
        for i = 1, 4 do
            install(vars(), { dict = dict, now = 1000 + i })
            access.run(site({ cc = cc }), { ip = '203.0.113.9' })
        end
        assert.are.equal('ban', out.page)
        assert.are.equal('CC', ngx.ctx.cdn_blocked_by)
        assert.are.equal('r1', ngx.ctx.cdn_cc_rule)
        cc.block_mode = 'DROP'
        install(vars(), { dict = dict, now = 1006 })
        access.run(site({ cc = cc }), { ip = '203.0.113.9' })
        assert.are.equal(444, out.exit)
    end)
    it('R-CC-04 the cookie carries the shared domain when it is valid for the site', function()
        local dict = install(vars())
        local cc = js_cc()
        cc.cookie_domain = 'example.com'
        access.run(site({ cc = cc }), { ip = '203.0.113.9' })
        local token = out.printed:match('name="token" value="([^"]+)"')
        local a, b, c = out.printed:match('var a=(%d+),b=(%d+),c=(%d+);')
        install(vars({ uri = challenge.ENDPOINT }), { method = 'POST', dict = dict, now = 1002,
            form = { token = token, answer = tostring(tonumber(a) * tonumber(b) + tonumber(c)), back = '/' } })
        access.run(site({ cc = cc }), { ip = '203.0.113.9' })
        assert.is_truthy(out.header['Set-Cookie']:find('Domain=example.com', 1, true))
    end)
    it('the 302 challenge redirects to the same URL with a pending cookie, then grants the cookie', function()
        local cc = js_cc()
        cc.group.rules[1].filter1 = { id = 'f2', type = 'REDIRECT302', params = { window_seconds = 60, allowed_failures = 2 } }
        local dict = install(vars())
        assert.is_true(access.run(site({ cc = cc }), { ip = '203.0.113.9' }))
        assert.are.equal('/p?a=1', out.redirected.location)
        local pending = out.header['Set-Cookie']:match(challenge.PENDING_NAME .. '=([^;]+)')
        assert.is_truthy(pending)
        install(vars({ http_cookie = challenge.PENDING_NAME .. '=' .. pending }), { dict = dict, now = 1001 })
        assert.is_false(access.run(site({ cc = cc }), { ip = '203.0.113.9' }))
        assert.is_truthy(out.header['Set-Cookie']:find(cookie.NAME .. '=', 1, true))
    end)
end)

describe('policy schema for ACL and CC', function()
    it('accepts a well-formed section and refuses malformed ones', function()
        schema.site({ acl = { default_action = 'ALLOW', rules = { { action = 'DENY',
            conditions = { { field = 'ip', op = 'eq', values = { '1.2.3.4' } } } } } }, cc = js_cc() })
        local function bad(mutate)
            local cc = js_cc()
            mutate(cc)
            assert.has_error(function() schema.site({ cc = cc }) end)
        end
        bad(function(cc) cc.key = 'short' end)
        bad(function(cc) cc.whitelist_seconds = 100 end)
        bad(function(cc) cc.block_mode = 'SPLASH' end)
        bad(function(cc) cc.group.rules[1].action = 'ALLOW' end)
        bad(function(cc) cc.group.rules[1].filter1.type = 'NOPE' end)
        bad(function(cc) cc.group.rules[1].filter1.params.window_seconds = 0 end)
        bad(function(cc) cc.group.rules[1].filter2 = cc.group.rules[1].filter1 end)
        bad(function(cc) cc.group.rules[1].matcher.conditions = {} end)
        bad(function(cc) cc.blacklist = { 'not an address' } end)
        bad(function(cc) cc.exceptions = { { id = '1', action = 'LOG', conditions = {} } } end)
        bad(function(cc) cc.switch = { qps = 0, group = cc.group } end)
        bad(function(cc) cc.switch = { qps = 10, group = { rules = { { id = '1' } } } } end)
        local full = js_cc()
        full.whitelist, full.blacklist = { '198.51.100.0/24' }, { '203.0.113.9' }
        full.exceptions = { { id = '1', action = 'ALLOW', conditions = { { field = 'uri_path', op = 'prefix', values = { '/' } } } } }
        full.switch = { qps = 100, group = js_cc().group }
        schema.site({ cc = full })
        assert.has_error(function() schema.site({ acl = { default_action = 'ALLOW', rules = {} } }) end)
        assert.has_error(function()
            schema.site({ acl = { default_action = 'ALLOW', rules = { { action = 'DENY',
                conditions = { { field = 'status_404_count', op = 'gt', values = { '3' } } } } } } })
        end)
    end)
end)

describe('M7-05 the site\'s own CC settings', function()
    local policy = require('cdn.policy')
    before_each(function() previous = _G.ngx; policy.value = {} end)
    after_each(function() _G.ngx = previous; policy.value = nil; package.loaded['cdn.error_page'] = nil end)

    local function with(extra)
        local cc = js_cc()
        for k, v in pairs(extra) do cc[k] = v end
        return site({ cc = cc })
    end

    it('R-CC-03 a site that sets no whitelist time uses the global one, else 21600 seconds', function()
        local cc = js_cc()
        cc.whitelist_seconds = 0
        schema.site({ cc = cc })
        assert.are.equal(21600, access.with_defaults(cc, nil).whitelist_seconds)
        assert.are.equal(7200, access.with_defaults(cc, { whitelist_seconds = 7200 }).whitelist_seconds)
        local view = access.with_defaults(cc, { whitelist_seconds = 7200 })
        assert.are.equal(cc.key, view.key, 'everything else is read through to the site')
        cc.whitelist_seconds = 900
        assert.are.equal(900, access.with_defaults(cc, { whitelist_seconds = 7200 }).whitelist_seconds, 'the site wins')
    end)

    it('R-CC-02 the site blacklist refuses the client before the rules, the whitelist skips them', function()
        local s = with({ blacklist = { '203.0.113.0/24' }, whitelist = { '198.51.100.7' } })
        install(vars())
        assert.is_true(access.run(s, { ip = '203.0.113.50' }))
        assert.are.equal('ban', out.page)
        install(vars())
        assert.is_false(access.run(s, { ip = '198.51.100.7' }))
        assert.is_nil(out.page)
        install(vars())
        assert.is_true(access.run(s, { ip = '192.0.2.1' }), 'everyone else meets the rules')
    end)

    it('R-CC-01 an ALLOW exception lets matching requests through before any rule', function()
        local s = with({ exceptions = { { id = '1', action = 'ALLOW',
            conditions = { { field = 'uri_path', op = 'prefix', values = { '/api/' } } } } } })
        install(vars({ uri = '/api/v1' }))
        assert.is_false(access.run(s, { ip = '192.0.2.1' }))
        install(vars({ uri = '/page' }))
        assert.is_true(access.run(s, { ip = '192.0.2.1' }), 'other paths still meet the rules')
    end)

    it('R-CC-02 a BLOCK exception refuses and bans the client, naming the exception', function()
        local s = with({ exceptions = { { id = '2', action = 'BLOCK',
            conditions = { { field = 'uri_path', op = 'prefix', values = { '/admin' } } } } } })
        local dict = install(vars({ uri = '/admin/x' }))
        assert.is_true(access.run(s, { ip = '192.0.2.1' }))
        assert.are.equal('ban', out.page)
        assert.are.equal('x2', dict:get('ban:7:192.0.2.1'))
        install(vars({ uri = '/other' }), { dict = dict })
        assert.is_true(access.run(s, { ip = '192.0.2.1' }) and out.page == 'ban', 'the ban holds on other paths')
    end)

    it('R-CC-01 the switch moves the site to the other group for five minutes when the rate is above the limit', function()
        local calm = { rules = {} }
        local s = with({ switch = { qps = 3, group = js_cc().group }, group = calm })
        local dict = install(vars(), { now = 1000 })
        for _ = 1, 3 do assert.is_false(access.run(s, { ip = '192.0.2.1' }), 'calm group lets everything in') end
        install(vars(), { dict = dict, now = 1000.1 })
        assert.is_true(access.run(s, { ip = '192.0.2.1' }), 'the fourth request in a second switches the group')
        assert.is_truthy(out.printed:find('name="token"', 1, true))
        assert.is_not_nil(dict:get('switch:7'))
        assert.is_not_nil(dict:lpop('switch_events'))
        -- Later, still inside the five minutes: the other group stays in force.
        install(vars(), { dict = dict, now = 1200 })
        assert.is_true(access.run(s, { ip = '192.0.2.1' }))
    end)
end)

describe('M7-04 firewall settings in the access phase', function()
    local policy = require('cdn.policy')
    local function firewall(extra)
        local value = { enabled = true, ban_seconds = 600, whitelist_seconds = 21600, block_mode = 'PAGE',
            auto_ipset_threshold = 0, tls_handshake_limit = 0, whitelist = {}, blacklist = {} }
        for k, v in pairs(extra or {}) do value[k] = v end
        policy.value = { firewall = { cc = value } }
    end
    before_each(function() previous = _G.ngx end)
    after_each(function() _G.ngx = previous; policy.value = nil; package.loaded['cdn.error_page'] = nil end)

    it('R-CC-02 the global blacklist refuses a client on every site, even one without CC', function()
        firewall({ blacklist = { '203.0.113.0/24', '2001:db8::/32' } })
        install(vars())
        assert.is_true(access.run(site(), { ip = '203.0.113.77' }))
        assert.are.equal('ban', out.page)
        assert.are.equal('CC', ngx.ctx.cdn_blocked_by)
        install(vars())
        assert.is_true(access.run(site(), { ip = '2001:db8::5' }))
        install(vars())
        assert.is_false(access.run(site(), { ip = '198.51.100.9' }))
    end)

    it('the global blacklist drops the connection when the default way is DROP', function()
        firewall({ blacklist = { '203.0.113.9' }, block_mode = 'DROP' })
        install(vars())
        assert.is_true(access.run(site(), { ip = '203.0.113.9' }))
        assert.are.equal(444, out.exit)
    end)

    it('a site may choose its own way to refuse, whatever the global default is', function()
        firewall({ blacklist = { '203.0.113.9' }, block_mode = 'DROP' })
        install(vars())
        local cc = js_cc()
        cc.block_mode = 'PAGE'
        assert.is_true(access.run(site({ cc = cc }), { ip = '203.0.113.9' }))
        assert.are.equal('ban', out.page)
    end)

    it('the global whitelist skips the CC rules of a site', function()
        firewall({ whitelist = { '198.51.100.0/24' } })
        install(vars())
        assert.is_false(access.run(site({ cc = js_cc() }), { ip = '198.51.100.5' }))
        assert.is_nil(out.page)
        install(vars())
        assert.is_false(access.run(site({ cc = js_cc() }), { ip = '198.51.100.250' }))
        install(vars())
        assert.is_true(access.run(site({ cc = js_cc() }), { ip = '203.0.113.5' }))
    end)

    it('the master switch turns every CC rule and list off, but not the ACL', function()
        firewall({ enabled = false, blacklist = { '203.0.113.9' } })
        local acl = { default_action = 'DENY', rules = { { action = 'ALLOW', conditions = { { field = 'ip', op = 'eq', values = { '198.51.100.1' } } } } } }
        install(vars())
        assert.is_false(access.run(site({ cc = js_cc() }), { ip = '203.0.113.9' }))
        install(vars())
        assert.is_true(access.run(site({ acl = acl }), { ip = '203.0.113.9' }))
        assert.are.equal('403', out.page)
    end)

    it('R-CC-02 a banned client is refused at once for the ban time, then released', function()
        firewall({ ban_seconds = 600 })
        local dict = install(vars({ uri = '/p' }))
        local cc = js_cc()
        cc.group.rules[1].filter1 = { id = 'f1', type = 'RATE', params = { window_seconds = 60, total_threshold = 1 } }
        local s = site({ cc = cc })
        assert.is_false(access.run(s, { ip = '203.0.113.9' }))
        assert.is_true(access.run(s, { ip = '203.0.113.9' }))
        assert.are.equal('ban', out.page)
        assert.is_not_nil(dict:get('ban:7:203.0.113.9'))
        -- The ban is on the client: other clients are unaffected, and lifting it frees the client.
        install(vars({ uri = '/p' }), { dict = dict })
        assert.is_false(access.run(s, { ip = '198.51.100.1' }))
        require('cdn.cc.firewall').unban(dict, '7', '203.0.113.9')
        assert.is_nil(dict:get('ban:7:203.0.113.9'))
    end)

    local function banning_site()
        local cc = js_cc()
        cc.group.rules[1].filter1 = { id = 'f1', type = 'RATE', params = { window_seconds = 60, total_threshold = 1 } }
        return site({ cc = cc })
    end

    it('R-CC-02 every ban is queued for the Agent; only with IPSET is it marked for the kernel (M7-07)', function()
        local firewall_module = require('cdn.cc.firewall')
        firewall({ block_mode = 'IPSET', ban_seconds = 600 })
        local dict = install(vars({ uri = '/p' }))
        local s = banning_site()
        access.run(s, { ip = '203.0.113.9' })
        assert.is_true(access.run(s, { ip = '203.0.113.9' }))
        local queued = firewall_module.drain(dict, 10)
        assert.are.equal(1, #queued)
        assert.are.equal('203.0.113.9', queued[1].network)
        assert.are.equal(600, queued[1].seconds)
        assert.are.equal('203.0.113.9', queued[1].ip)
        assert.is_true(queued[1].kernel)
        assert.are.same({}, firewall_module.drain(dict, 10))
        firewall({ block_mode = 'PAGE' })
        dict = install(vars({ uri = '/p' }))
        access.run(s, { ip = '203.0.113.10' })
        access.run(s, { ip = '203.0.113.10' })
        local reported = firewall_module.drain(dict, 10)
        assert.are.equal(1, #reported)
        assert.are.equal('203.0.113.10', reported[1].ip)
        assert.is_false(reported[1].kernel)
    end)

    it('R-CC-02 too many bans in a minute switch to IPSET by themselves, and back after a while', function()
        local firewall_module = require('cdn.cc.firewall')
        firewall({ block_mode = 'PAGE', auto_ipset_threshold = 2 })
        local dict = install(vars({ uri = '/p' }), { now = 6000 })
        local fw = policy.value.firewall.cc
        for i = 1, 3 do firewall_module.punish(dict, fw, '7', '203.0.113.' .. i, 60, 'r', 6000) end
        assert.is_true(firewall_module.ipset_active(dict, fw))
        -- All three are reported; only the third, after the switch, goes to the kernel.
        local queued = firewall_module.drain(dict, 10)
        assert.are.equal(3, #queued)
        assert.are.same({ false, false, true }, { queued[1].kernel, queued[2].kernel, queued[3].kernel })
        dict.set(dict, 'ipset:auto', nil)
        assert.is_false(firewall_module.ipset_active(dict, fw))
    end)

    it('R-CC-02 an IPv6 ban is queued as the /64 the client rotates inside', function()
        local firewall_module = require('cdn.cc.firewall')
        assert.are.equal('2001:db8:1:2::/64', firewall_module.network('2001:db8:1:2:aaaa:bbbb:cccc:dddd'))
        assert.are.equal('203.0.113.9', firewall_module.network('203.0.113.9'))
    end)

    it('the queue keeps only the newest bans', function()
        local firewall_module = require('cdn.cc.firewall')
        local dict = fake_dict()
        for i = 1, firewall_module.MAX_EVENTS + 5 do
            firewall_module.punish(dict, { block_mode = 'IPSET' }, '7', '10.0.' .. math.floor(i / 250) .. '.' .. (i % 250), 60, 'r', 100)
        end
        assert.are.equal(firewall_module.MAX_EVENTS, #firewall_module.drain(dict, 5000))
    end)

    describe('R-CC-08 search engine crawlers', function()
        local crawler = require('cdn.cc.crawler')
        local bot = 'Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)'
        local function crawler_site(action)
            local cc = js_cc()
            cc.crawler = action
            return site({ cc = cc })
        end

        it('treats a claimed crawler as a normal client and asks the Agent to check it', function()
            local dict = install(vars({ http_user_agent = bot }))
            assert.is_true(access.run(crawler_site('ALLOW'), { ip = '66.249.66.1' }), 'the JS challenge is shown')
            assert.are.same({ { engine = 'google', ip = '66.249.66.1' } }, crawler.drain(dict, 10))
            install(vars({ http_user_agent = bot }), { dict = dict })
            access.run(crawler_site('ALLOW'), { ip = '66.249.66.1' })
            assert.are.same({}, crawler.drain(dict, 10), 'the same address is not asked again for a while')
        end)

        it('lets a verified crawler through and refuses it when the site says BLOCK', function()
            local dict = install(vars({ http_user_agent = bot }))
            crawler.record(dict, 'google', '66.249.66.1', true)
            assert.is_false(access.run(crawler_site('ALLOW'), { ip = '66.249.66.1' }))
            install(vars({ http_user_agent = bot }), { dict = dict })
            assert.is_true(access.run(crawler_site('BLOCK'), { ip = '66.249.66.1' }))
            assert.are.equal('ban', out.page)
        end)

        it('does not trust a forged User-Agent once the address failed the check', function()
            local dict = install(vars({ http_user_agent = bot }))
            crawler.record(dict, 'google', '203.0.113.9', false)
            assert.is_true(access.run(crawler_site('ALLOW'), { ip = '203.0.113.9' }), 'treated as a normal client')
            assert.is_truthy(out.printed:find('name="token"', 1, true), 'the challenge page is shown')
        end)

        it('a site that leaves crawlers alone never asks', function()
            local dict = install(vars({ http_user_agent = bot }))
            access.run(site({ cc = js_cc() }), { ip = '66.249.66.1' })
            assert.are.same({}, crawler.drain(dict, 10))
        end)

        it('knows the engines by their User-Agent', function()
            assert.are.equal('bing', crawler.claimed('Mozilla/5.0 (compatible; bingbot/2.0)'))
            assert.are.equal('baidu', crawler.claimed('Mozilla/5.0 (compatible; Baiduspider/2.0)'))
            assert.are.equal('shenma', crawler.claimed('YisouSpider'))
            assert.are.equal('qihoo360', crawler.claimed('Mozilla/5.0 360Spider'))
            assert.is_nil(crawler.claimed('Mozilla/5.0 Firefox/120'))
            assert.is_nil(crawler.claimed(nil))
        end)
    end)

    it('without a firewall section the rules behave as before', function()
        policy.value = {}
        install(vars())
        assert.is_true(access.run(site({ cc = js_cc() }), { ip = '203.0.113.9' }), 'the first view of a JS challenge is shown')
    end)
end)
