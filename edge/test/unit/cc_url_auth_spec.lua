-- M7-03 / §9.12 URL 鉴权: signatures of both modes, the failure policy, log redaction.
-- The expected signatures were computed outside Lua with hashlib from the documented formulas.
require('test.unit.lua_json')
local crypto = require('cdn.cc.crypto')
crypto.sha256 = require('test.unit.sha256_pure')
local md5 = require('test.unit.md5_pure')
local engine = require('cdn.cc.engine')
local handlers = require('cdn.cc.handlers')
local url_auth = require('cdn.cc.url_auth')
local schema = require('cdn.cc.schema')

local SECRET = 'test-only-secret'
local STAMP = '1800000000'
local NOW = 1800000000
local VECTORS = {
    A = 'b9fefdea780d2a0f825e1c0b95d785d8',
    A_IP = 'f31b27d854aa71764faae971454d6b77',
    B = 'b46a6d45ce6a0ffcccc9475dcad47b4a',
    B_IP = 'd28a168de1d6f5c84fdbc2f001e113ae',
}

local function fake_dict()
    local data = {}
    return {
        get = function(_, key) return data[key] end,
        incr = function(_, key, by, init) data[key] = (data[key] or init) + by; return data[key] end,
    }
end

local function env_at(now, dict)
    return { now = now or NOW, dict = dict or fake_dict(), md5 = md5, handlers = handlers,
        regex = function(subject, pattern) return subject:find(pattern) ~= nil end,
        crc32 = function(text) return #text end }
end

local function filter(extra)
    local params = { mode = 'A', secret = SECRET, sign_param = 'sign', time_param = 't', max_skew_seconds = 300, max_uses = 0,
        window_seconds = 60, allowed_failures = 2 }
    for k, v in pairs(extra or {}) do params[k] = v end
    if params.mode == 'B' then params.time_param = nil end
    return { id = '20', type = 'URL_AUTH', params = params }
end

local function request(args, overrides)
    local value = { site_id = '7', ip = '203.0.113.9', uri_path = '/Video/Movie.MP4', args = args }
    for k, v in pairs(overrides or {}) do value[k] = v end
    return value
end

local function a(sign, stamp) return { sign = sign, t = stamp or STAMP } end

describe('URL authentication mode A', function()
    it('accepts md5(secret + lower-case path + timestamp)', function()
        assert.is_true(url_auth.check(env_at(), filter(), request(a(VECTORS.A))))
    end)
    it('is not case sensitive in the hex digest', function()
        assert.is_true(url_auth.check(env_at(), filter(), request(a(VECTORS.A:upper()))))
    end)
    it('refuses a wrong, missing or malformed signature', function()
        local env = env_at()
        local _, reason = url_auth.check(env, filter(), request(a(VECTORS.B)))
        assert.equals('SIGN_WRONG', reason)
        _, reason = url_auth.check(env, filter(), request({ t = STAMP }))
        assert.equals('SIGN_MISSING', reason)
        _, reason = url_auth.check(env, filter(), request({ sign = 'xyz', t = STAMP }))
        assert.equals('SIGN_INVALID', reason)
        _, reason = url_auth.check(env, filter(), request({ sign = VECTORS.A }))
        assert.equals('TIME_INVALID', reason)
        _, reason = url_auth.check(env, filter(), request({ sign = VECTORS.A, t = '18e8' }))
        assert.equals('TIME_INVALID', reason)
        _, reason = url_auth.check(env, filter(), request({ sign = { VECTORS.A, VECTORS.A }, t = STAMP }))
        assert.equals('SIGN_MISSING', reason)
    end)
    it('refuses another path and another secret', function()
        assert.is_false(url_auth.check(env_at(), filter(), request(a(VECTORS.A), { uri_path = '/video/other.mp4' })))
        assert.is_false(url_auth.check(env_at(), filter({ secret = 'another-secret-value' }), request(a(VECTORS.A))))
    end)
    it('honours the time difference in both directions', function()
        assert.is_true(url_auth.check(env_at(NOW + 300), filter(), request(a(VECTORS.A))))
        assert.is_true(url_auth.check(env_at(NOW - 300), filter(), request(a(VECTORS.A))))
        local _, reason = url_auth.check(env_at(NOW + 301), filter(), request(a(VECTORS.A)))
        assert.equals('EXPIRED', reason)
        _, reason = url_auth.check(env_at(NOW - 301), filter(), request(a(VECTORS.A)))
        assert.equals('EXPIRED', reason)
    end)
    it('adds the client address when IP authentication is on', function()
        local f = filter({ ip_auth = true })
        assert.is_true(url_auth.check(env_at(), f, request(a(VECTORS.A_IP))))
        assert.is_false(url_auth.check(env_at(), f, request(a(VECTORS.A_IP), { ip = '203.0.113.10' })))
        assert.is_false(url_auth.check(env_at(), f, request(a(VECTORS.A))))
    end)
    it('reads the parameter names from the filter', function()
        local f = filter({ sign_param = 'token', time_param = 'ts' })
        assert.is_true(url_auth.check(env_at(), f, request({ token = VECTORS.A, ts = STAMP })))
        assert.is_false(url_auth.check(env_at(), f, request(a(VECTORS.A))))
    end)
    it('has no secret, no check', function()
        local _, reason = url_auth.check(env_at(), filter({ secret = '' }), request(a(VECTORS.A)))
        assert.equals('NO_SECRET', reason)
    end)
end)

describe('URL authentication mode B', function()
    local function b(hash, uid) return { sign = STAMP .. '-abc123XYZ-' .. (uid or '0') .. '-' .. hash } end
    it('accepts timestamp-rand-uid-md5(uri-timestamp-rand-uid-secret)', function()
        assert.is_true(url_auth.check(env_at(), filter({ mode = 'B' }), request(b(VECTORS.B))))
    end)
    it('adds the client address at the end when IP authentication is on', function()
        local f = filter({ mode = 'B', ip_auth = true })
        assert.is_true(url_auth.check(env_at(), f, request(b(VECTORS.B_IP))))
        assert.is_false(url_auth.check(env_at(), f, request(b(VECTORS.B_IP), { ip = '198.51.100.1' })))
        assert.is_false(url_auth.check(env_at(), f, request(b(VECTORS.B))))
    end)
    it('needs uid 0 and four well-formed parts', function()
        local f = filter({ mode = 'B' })
        assert.is_false(url_auth.check(env_at(), f, request(b(VECTORS.B, '1'))))
        assert.is_false(url_auth.check(env_at(), f, request({ sign = VECTORS.B })))
        assert.is_false(url_auth.check(env_at(), f, request({ sign = STAMP .. '-abc-0-zz' })))
    end)
    it('refuses an expired signature', function()
        local _, reason = url_auth.check(env_at(NOW + 1000), filter({ mode = 'B' }), request(b(VECTORS.B)))
        assert.equals('EXPIRED', reason)
    end)
end)

describe('URL authentication limits', function()
    it('counts uses of one signature when max_uses is set', function()
        local env, f = env_at(), filter({ max_uses = 2 })
        assert.is_true(url_auth.check(env, f, request(a(VECTORS.A))))
        assert.is_true(url_auth.check(env, f, request(a(VECTORS.A))))
        local ok, reason = url_auth.check(env, f, request(a(VECTORS.A)))
        assert.is_false(ok)
        assert.equals('USES_EXHAUSTED', reason)
    end)
    it('does not limit uses when max_uses is zero', function()
        local env, f = env_at(), filter({ max_uses = 0 })
        for _ = 1, 50 do assert.is_true(url_auth.check(env, f, request(a(VECTORS.A)))) end
    end)
    it('refuses every request with a bad signature, and fails the filter after the allowed failures', function()
        local env, f = env_at(), filter({ allowed_failures = 2 })
        local bad = request(a('0123456789abcdef0123456789abcdef'))
        assert.equals('deny', (url_auth.handle(env, nil, bad, f)))
        assert.equals('deny', (url_auth.handle(env, nil, bad, f)))
        assert.equals('fail', (url_auth.handle(env, nil, bad, f)))
        -- A good signature still passes, and failures are counted per client.
        assert.equals('pass', (url_auth.handle(env, nil, request(a(VECTORS.A)), f)))
        assert.equals('deny', (url_auth.handle(env, nil, request(a('0123456789abcdef0123456789abcdef'), { ip = '198.51.100.7' }), f)))
    end)
    it('bans at the first failure when no failures are allowed', function()
        assert.equals('fail', (url_auth.handle(env_at(), nil, request({}), filter({ allowed_failures = 0 }))))
    end)
end)

local function rule(f, action)
    return { id = 'r1', enabled = true, action = action or 'BLOCK', match_mode = 'STOP', filter1 = f,
        matcher = { conditions = { { field = 'uri_path', op = 'prefix', values = { '/video/' } } } } }
end
local function cc_with(r) return { key = 'test-only-key-0123456789abcdef-xyz', digest = 'd', whitelist_seconds = 3600, group = { rules = { r } } } end

describe('URL authentication in a rule', function()
    local function run(r, req, env)
        req.uri_path = req.uri_path or '/video/a.mp4'
        return engine.evaluate(env or env_at(), cc_with(r), req)
    end
    it('lets a signed request through and refuses an unsigned one with a 403, not a ban', function()
        local f = filter({ allowed_failures = 1 })
        local env = env_at()
        local signed = request(a(VECTORS.A), { uri_path = '/Video/Movie.MP4' })
        assert.equals('pass', run(rule(f), signed, env).kind)
        local unsigned = request({}, { uri_path = '/video/a.mp4' })
        assert.equals('deny', run(rule(f), unsigned, env).kind)
        assert.equals('block', run(rule(f), unsigned, env).kind)
    end)
    it('a LOG rule only writes a log entry', function()
        local decision = run(rule(filter(), 'LOG'), request({}, { uri_path = '/video/a.mp4' }))
        assert.equals('pass', decision.kind)
        assert.equals(1, #decision.logs)
    end)
    it('leaves paths outside the matcher alone', function()
        assert.equals('pass', run(rule(filter()), request({}, { uri_path = '/other' })).kind)
    end)
    it('tries filter 2 when the signature is bad', function()
        local r = rule(filter())
        r.filter2 = { id = '21', type = 'RATE', params = { window_seconds = 10, total_threshold = 100 } }
        assert.equals('pass', run(r, request({}, { uri_path = '/video/a.mp4' })).kind)
    end)
end)

describe('URL authentication bookkeeping', function()
    it('lists the signature parameters of a group once and keeps the answer', function()
        local cc = cc_with(rule(filter()))
        cc.group.rules[2] = rule(filter({ sign_param = 'sign', time_param = 't' }))
        cc.group.rules[2].id = 'r2'
        assert.same({ 'sign', 't' }, url_auth.names(cc))
        assert.equals(cc.url_auth_names, url_auth.names(cc))
        assert.same({}, url_auth.names({ group = { rules = {} } }))
        assert.same({ 'sign' }, url_auth.names(cc_with(rule(filter({ mode = 'B' })))))
    end)
    it('the node refuses a malformed URL_AUTH filter when loading the policy', function()
        local function load(extra)
            local f = filter(extra)
            f.params.max_skew_seconds = extra and extra.max_skew_seconds or 300
            schema.cc(cc_with(rule(f)))
        end
        assert.has_no.errors(function() load() end)
        assert.has_no.errors(function() load({ mode = 'B' }) end)
        for index, bad in ipairs({
            { mode = 'C' }, { secret = 'short' }, { secret = 'has space inside' }, { sign_param = 'bad name' },
            { time_param = 'sign' }, { max_skew_seconds = 0 }, { max_uses = -1 }, { ip_auth = 'yes' },
        }) do
            assert.is_false(pcall(load, bad), "case " .. index)
        end
        local both = filter({ mode = 'B' })
        both.params.time_param = 't'
        assert.has.errors(function() schema.cc(cc_with(rule(both))) end)
    end)
end)

describe('URL authentication in the logs', function()
    local redact
    before_each(function()
        _G.ngx = _G.ngx or {}
        _G.ngx.unescape_uri = _G.ngx.unescape_uri or function(value) return value end
        redact = require('cdn.redact')
    end)
    it('leaves the signature and timestamp out of the logged URL and arguments', function()
        local names = { 'sign', 't' }
        assert.equals('/video/a.mp4?sign=[REDACTED]&t=[REDACTED]&id=7',
            redact.url('/video/a.mp4?sign=0123456789abcdef&t=1800000000&id=7', names))
        assert.equals('sign=[REDACTED]&id=7', redact.query('sign=abc&id=7', names))
        assert.equals('SIGN=[REDACTED]', redact.query('SIGN=abc', names))
    end)
    it('without extra names only the usual secrets are hidden', function()
        assert.equals('/x?sign=abc&token=[REDACTED]', redact.url('/x?sign=abc&token=zzz'))
    end)
end)

describe('§9.12 signatures in the access log', function()
    local previous_ngx, previous_policy, logger
    before_each(function()
        previous_ngx, previous_policy = _G.ngx, package.loaded['cdn.policy']
        package.loaded['cdn.policy'] = { version = '1', value = { node = { id = '1' } } }
        package.loaded['cdn.logger'] = nil
        _G.ngx = { config = { subsystem = 'http' }, ctx = {}, resp = { get_headers = function() return {} end },
            unescape_uri = function(value) return value end,
            var = { request_uri = '/v.mp4?sign=0123&t=1800000000&id=7', args = 'sign=0123&t=1800000000&id=7',
                http_referer = 'http://www.example.com/p?sign=4567', http_user_agent = 'test' } }
        logger = require('cdn.logger')
    end)
    after_each(function()
        _G.ngx, package.loaded['cdn.policy'], package.loaded['cdn.logger'] = previous_ngx, previous_policy, nil
    end)
    local function group(filter1)
        return { rules = { { filter1 = filter1 } } }
    end
    -- No CC rule runs here: the request may have been refused by a ban or let through by a whitelist.
    local function logged(cc)
        _G.ngx.ctx.cdn_resource = { id = '7', cc = cc }
        logger.headers()
        return _G.ngx.var.cdn_uri, _G.ngx.var.cdn_args, _G.ngx.var.cdn_referer
    end
    it('are left out even when the request never reached the CC rules', function()
        local uri, args, referer = logged({ group = group(filter()) })
        assert.equals('/v.mp4?sign=[REDACTED]&t=[REDACTED]&id=7', uri)
        assert.equals('sign=[REDACTED]&t=[REDACTED]&id=7', args)
        assert.equals('http://www.example.com/p?sign=[REDACTED]', referer)
    end)
    it('are left out for the group the site may switch to', function()
        local uri = logged({ group = group({ type = 'JS' }), switch = { qps = 100, group = group(filter()) } })
        assert.equals('/v.mp4?sign=[REDACTED]&t=[REDACTED]&id=7', uri)
    end)
    it('stay as they are on a site without URL authentication', function()
        local uri = logged({ group = group({ type = 'JS' }) })
        assert.equals('/v.mp4?sign=0123&t=1800000000&id=7', uri)
    end)
end)
