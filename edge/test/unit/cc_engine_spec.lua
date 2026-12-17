-- M7-02 / R-CC-01 / R-CC-02 / R-CC-03: rule groups, rate filter, challenges and cookies.
local crypto = require('cdn.cc.crypto')
crypto.sha256 = require('test.unit.sha256_pure')
local engine = require('cdn.cc.engine')
local challenge = require('cdn.cc.challenge')
local cookie = require('cdn.cc.cookie')
local pages = require('cdn.cc.pages')

local function fake_dict()
    local data = {}
    return {
        get = function(_, key) return data[key] end,
        incr = function(_, key, by, init) data[key] = (data[key] or init) + by; return data[key] end,
    }
end

local counter = 0
local function env_at(dict, now)
    return {
        now = now, dict = dict,
        regex = function(subject, pattern) return subject:find(pattern) ~= nil end,
        crc32 = function(text) local n = 0; for i = 1, #text do n = (n * 31 + text:byte(i)) % 4294967296 end; return n end,
        random = function(n)
            counter = counter + 1
            local out = {}
            for i = 1, n do out[i] = string.char((counter * 37 + i * 11) % 256) end
            return table.concat(out)
        end,
        handlers = {},
    }
end

local ALL = { conditions = { { field = 'uri_path', op = 'prefix', values = { '/' } } } }
local function filter(id, type_, params) return { id = id, type = type_, params = params } end
local function rule(id, matcher, f1, f2, action, mode)
    return { id = id, enabled = true, matcher = matcher, filter1 = f1, filter2 = f2, action = action or 'BLOCK',
        match_mode = mode or 'STOP' }
end
local function site_cc(rules, extra)
    local value = { key = 'test-only-key-0123456789abcdef', digest = 'd1', whitelist_seconds = 3600, group = { rules = rules } }
    for k, v in pairs(extra or {}) do value[k] = v end
    return value
end
local function request(overrides)
    local value = { site_id = '7', ip = '203.0.113.9', uri_path = '/p', uri = '/p', site_hosts = { 'www.example.com' },
        headers = {}, method = 'GET', accept_language = 'en' }
    for k, v in pairs(overrides or {}) do value[k] = v end
    return value
end

describe('R-CC-01 rate filter and the action', function()
    local rate = filter('f1', 'RATE', { window_seconds = 10, total_threshold = 5, url_threshold = 0 })
    local cc = site_cc({ rule('r1', ALL, rate, nil, 'BLOCK') })
    it('passes up to the threshold and blocks beyond it', function()
        local dict = fake_dict()
        for _ = 1, 5 do assert.are.equal('pass', engine.evaluate(env_at(dict, 1000), cc, request()).kind) end
        local decision = engine.evaluate(env_at(dict, 1000), cc, request())
        assert.are.equal('block', decision.kind)
        assert.are.equal('r1', decision.rule.id)
    end)
    it('counts each client and each window separately', function()
        local dict = fake_dict()
        for _ = 1, 6 do engine.evaluate(env_at(dict, 1000), cc, request()) end
        assert.are.equal('pass', engine.evaluate(env_at(dict, 1000), cc, request({ ip = '203.0.113.10' })).kind)
        assert.are.equal('pass', engine.evaluate(env_at(dict, 1100), cc, request()).kind)
    end)
    it('the same-URL threshold fails on one hot URL even when the total is low', function()
        local url_rate = filter('f2', 'RATE', { window_seconds = 10, total_threshold = 1000, url_threshold = 3 })
        local url_cc = site_cc({ rule('r1', ALL, url_rate) })
        local dict = fake_dict()
        for _ = 1, 3 do assert.are.equal('pass', engine.evaluate(env_at(dict, 5), url_cc, request()).kind) end
        assert.are.equal('block', engine.evaluate(env_at(dict, 5), url_cc, request()).kind)
        assert.are.equal('pass', engine.evaluate(env_at(dict, 5), url_cc, request({ uri_path = '/other' })).kind)
    end)
    it('a rule that does not match its matcher does nothing', function()
        local only_api = { conditions = { { field = 'uri_path', op = 'prefix', values = { '/api' } } } }
        local scoped = site_cc({ rule('r1', only_api, filter('f', 'RATE', { window_seconds = 10, total_threshold = 1 })) })
        local dict = fake_dict()
        for _ = 1, 5 do assert.are.equal('pass', engine.evaluate(env_at(dict, 1), scoped, request()).kind) end
    end)
end)

describe('R-CC-02 LOG action and R-CC-01 match mode', function()
    local tight = filter('t', 'RATE', { window_seconds = 10, total_threshold = 1 })
    it('a failing LOG rule only records and the later rule still runs', function()
        local cc = site_cc({
            rule('log', ALL, tight, nil, 'LOG', 'CONTINUE'),
            rule('block', ALL, filter('t2', 'RATE', { window_seconds = 10, total_threshold = 1 }), nil, 'BLOCK', 'STOP'),
        })
        local dict = fake_dict()
        engine.evaluate(env_at(dict, 1), cc, request())
        local decision = engine.evaluate(env_at(dict, 1), cc, request())
        assert.are.equal('block', decision.kind)
        assert.are.equal('log', decision.logs[1].rule_id)
    end)
    it('a LOG rule alone never blocks', function()
        local cc = site_cc({ rule('log', ALL, tight, nil, 'LOG', 'CONTINUE') })
        local dict = fake_dict()
        for _ = 1, 4 do
            local decision = engine.evaluate(env_at(dict, 1), cc, request())
            assert.are.equal('pass', decision.kind)
        end
    end)
    it('STOP ends the evaluation after a matched rule, CONTINUE goes on', function()
        local easy = filter('e', 'RATE', { window_seconds = 10, total_threshold = 1000 })
        local strict = filter('s', 'RATE', { window_seconds = 10, total_threshold = 1 })
        local stopping = site_cc({ rule('a', ALL, easy, nil, 'BLOCK', 'STOP'), rule('b', ALL, strict, nil, 'BLOCK') })
        local continuing = site_cc({ rule('a', ALL, easy, nil, 'BLOCK', 'CONTINUE'), rule('b', ALL, strict, nil, 'BLOCK') })
        local d1, d2 = fake_dict(), fake_dict()
        for _ = 1, 3 do
            assert.are.equal('pass', engine.evaluate(env_at(d1, 1), stopping, request()).kind)
        end
        engine.evaluate(env_at(d2, 1), continuing, request())
        assert.are.equal('block', engine.evaluate(env_at(d2, 1), continuing, request()).kind)
    end)
    it('a disabled rule is skipped', function()
        local off = rule('off', ALL, tight)
        off.enabled = false
        local dict = fake_dict()
        for _ = 1, 4 do assert.are.equal('pass', engine.evaluate(env_at(dict, 1), site_cc({ off }), request()).kind) end
    end)
    it('an unknown filter type fails closed', function()
        local cc = site_cc({ rule('x', ALL, filter('u', 'MYSTERY', { window_seconds = 10 })) })
        assert.are.equal('block', engine.evaluate(env_at(fake_dict(), 1), cc, request()).kind)
    end)
end)

describe('R-CC-01 two filters', function()
    local rate = filter('rate', 'RATE', { window_seconds = 10, total_threshold = 2 })
    local slide = filter('slide', 'SLIDE_SIMPLE', { window_seconds = 60, allowed_failures = 1 })
    local cc = site_cc({ rule('r', ALL, rate, slide, 'BLOCK') })
    it('filter 1 failing hands over to filter 2, which shows its challenge', function()
        local dict = fake_dict()
        for _ = 1, 2 do assert.are.equal('pass', engine.evaluate(env_at(dict, 100), cc, request()).kind) end
        local decision = engine.evaluate(env_at(dict, 100), cc, request())
        assert.are.equal('challenge', decision.kind)
        assert.are.equal('SLIDE_SIMPLE', decision.challenge.type)
    end)
    it('both failing executes the action', function()
        local dict = fake_dict()
        local kinds = {}
        for i = 1, 6 do kinds[i] = engine.evaluate(env_at(dict, 100), cc, request()).kind end
        -- requests 1-2 pass, then the slide is shown for the free view and one failure, then block.
        assert.are.same({ 'pass', 'pass', 'challenge', 'challenge', 'block', 'block' }, kinds)
    end)
    it('a verified client passes filter 2 and is never blocked', function()
        local dict = fake_dict()
        local value = cookie.issue(cc, '7', '203.0.113.9', 100)
        for _ = 1, 10 do
            local decision = engine.evaluate(env_at(dict, 100), cc, request({ cookie_header = cookie.NAME .. '=' .. value }))
            assert.are.equal('pass', decision.kind)
        end
    end)
end)

describe('R-CC-03 challenges and the verification cookie', function()
    local js = filter('js', 'JS', { window_seconds = 60, allowed_failures = 2 })
    local cc = site_cc({ rule('r', ALL, js) }, { cookie_domain = 'example.com' })

    local function solve(env, req, challenge_type)
        local status, headers, body = challenge.render(env, cc, req, challenge_type)
        assert.are.equal(503, status)
        assert.are.equal('no-store, private', headers['Cache-Control'])
        return body, body:match('name="token" value="([^"]+)"')
    end

    it('serves the JS challenge, then accepts the right answer and sets a cookie', function()
        local dict = fake_dict()
        local env = env_at(dict, 500)
        local decision = engine.evaluate(env, cc, request())
        assert.are.equal('challenge', decision.kind)
        local body, token = solve(env, request(), 'JS')
        local a, b, c = body:match('var a=(%d+),b=(%d+),c=(%d+);')
        local answer = tostring(tonumber(a) * tonumber(b) + tonumber(c))
        local header, kind = engine.verify(env_at(dict, 502), cc, request(), token, answer)
        assert.are.equal('JS', kind)
        assert.is_truthy(header:find('Domain=example.com', 1, true))
        local value = header:match(cookie.NAME .. '=([^;]+)')
        assert.are.equal('pass', engine.evaluate(env_at(dict, 503), cc, request({ cookie_header = cookie.NAME .. '=' .. value })).kind)
    end)
    it('refuses a wrong answer, a token for another client, and an expired token', function()
        local env = env_at(fake_dict(), 500)
        local _, token = solve(env, request(), 'JS')
        assert.is_nil(engine.verify(env_at(fake_dict(), 501), cc, request(), token, 'wrong'))
        local _, why = engine.verify(env_at(fake_dict(), 501), cc, request({ ip = '198.51.100.1' }), token, '1')
        assert.are.equal('TOKEN_FOREIGN', why)
        _, why = engine.verify(env_at(fake_dict(), 500 + challenge.TOKEN_SECONDS + 1), cc, request(), token, '1')
        assert.are.equal('TOKEN_EXPIRED', why)
        _, why = engine.verify(env_at(fake_dict(), 501), cc, request({ site_id = '8' }), token, '1')
        assert.are.equal('TOKEN_FOREIGN', why)
        _, why = engine.verify(env_at(fake_dict(), 501), cc, request(), token .. 'x', '1')
        assert.are.equal('TOKEN_INVALID', why)
    end)
    it('a token signed under other settings keys is refused', function()
        local env = env_at(fake_dict(), 500)
        local _, token = solve(env, request(), 'JS')
        local other = site_cc({ rule('r', ALL, js) })
        other.key = 'a-different-key-0123456789abcdef0'
        local _, why = engine.verify(env_at(fake_dict(), 501), other, request(), token, '1')
        assert.are.equal('TOKEN_INVALID', why)
    end)
    it('the 5 second shield refuses an answer that arrives too early', function()
        local env = env_at(fake_dict(), 500)
        local body, token = solve(env, request(), 'SHIELD5')
        local answer = body:match("value='(shield%x+)'")
        assert.is_truthy(answer)
        local _, why = engine.verify(env_at(fake_dict(), 502), cc, request(), token, answer)
        assert.are.equal('TOO_FAST', why)
        local header = engine.verify(env_at(fake_dict(), 506), cc, request(), token, answer)
        assert.is_truthy(header)
    end)
    it('simple click and slide challenges verify with their embedded answer', function()
        for _, kind in ipairs({ 'CLICK_SIMPLE', 'SLIDE_SIMPLE' }) do
            local env = env_at(fake_dict(), 500)
            local body, token = solve(env, request(), kind)
            local answer = body:match("value='(" .. kind:lower() .. "%x+)'")
            assert.is_truthy(answer, kind)
            assert.is_truthy(engine.verify(env_at(fake_dict(), 502), cc, request(), token, answer))
            assert.is_nil(engine.verify(env_at(fake_dict(), 502), cc, request(), token, 'nope'))
        end
    end)
    it('a client that ignores the challenge runs out of allowed failures and is blocked', function()
        local blocking = site_cc({ rule('r', ALL, js, nil, 'BLOCK') })
        local dict = fake_dict()
        local kinds = {}
        for i = 1, 5 do kinds[i] = engine.evaluate(env_at(dict, 500 + i), blocking, request()).kind end
        assert.are.same({ 'challenge', 'challenge', 'challenge', 'block', 'block' }, kinds)
    end)
    it('changing the settings digest invalidates a cookie already issued', function()
        local value = cookie.issue(cc, '7', '203.0.113.9', 500)
        local changed = site_cc({ rule('r', ALL, js) }, { digest = 'd2' })
        local decision = engine.evaluate(env_at(fake_dict(), 501), changed, request({ cookie_header = cookie.NAME .. '=' .. value }))
        assert.are.equal('challenge', decision.kind)
    end)
end)

describe('302 challenge', function()
    local redirect = filter('r302', 'REDIRECT302', { window_seconds = 60, allowed_failures = 1 })
    local cc = site_cc({ rule('r', ALL, redirect) })
    it('a client that returns with its pending cookie is verified and granted a cookie', function()
        local dict = fake_dict()
        local first = engine.evaluate(env_at(dict, 500), cc, request())
        assert.are.equal('challenge', first.kind)
        assert.are.equal('REDIRECT302', first.challenge.type)
        local set = challenge.pending_header(env_at(dict, 500), cc, request())
        local value = set:match(challenge.PENDING_NAME .. '=([^;]+)')
        local second = engine.evaluate(env_at(dict, 501), cc,
            request({ cookie_header = challenge.PENDING_NAME .. '=' .. value }))
        assert.are.equal('pass', second.kind)
        assert.is_true(second.grant)
    end)
    it('rejects a pending cookie from another client or one that is too old', function()
        local dict = fake_dict()
        local set = challenge.pending_header(env_at(dict, 500), cc, request())
        local value = set:match(challenge.PENDING_NAME .. '=([^;]+)')
        local header = challenge.PENDING_NAME .. '=' .. value
        assert.are.equal('challenge', engine.evaluate(env_at(fake_dict(), 501), cc,
            request({ ip = '198.51.100.1', cookie_header = header })).kind)
        assert.are.equal('challenge', engine.evaluate(env_at(fake_dict(), 600), cc,
            request({ cookie_header = header })).kind)
    end)
    it('a script without a cookie jar loops until it is blocked', function()
        local dict = fake_dict()
        local blocking = site_cc({ rule('r', ALL, redirect, nil, 'BLOCK') })
        local kinds = {}
        for i = 1, 4 do kinds[i] = engine.evaluate(env_at(dict, 500 + i), blocking, request()).kind end
        assert.are.same({ 'challenge', 'challenge', 'block', 'block' }, kinds)
    end)
end)

describe('challenge pages', function()
    it('escape every dynamic value and pick the language', function()
        assert.are.equal('&lt;a href=&quot;x&quot;&gt;&amp;&#39;', pages.escape([[<a href="x">&']]))
        assert.are.equal('zh', pages.language('zh-CN,zh;q=0.9'))
        assert.are.equal('en', pages.language('en-US'))
        assert.are.equal('en', pages.language(nil))
    end)
    it('the verify form only returns to a local path', function()
        for _, bad in ipairs({ '//evil.example', 'http://evil.example', '', 'x', '/a\nb', '/a\\b', challenge.ENDPOINT }) do
            assert.are.equal('/', challenge.back_target(bad), bad)
        end
        assert.are.equal('/a/b?c=d', challenge.back_target('/a/b?c=d'))
    end)
    it('a hostile back value cannot break out of the form', function()
        local env = env_at(fake_dict(), 500)
        local cc = site_cc({})
        local _, _, body = challenge.render(env, cc, request({ back = '/x"><script>alert(1)</script>' }), 'JS')
        assert.is_nil(body:find('<script>alert', 1, true))
    end)
end)
