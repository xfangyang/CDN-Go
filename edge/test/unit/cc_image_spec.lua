-- M7-02 / R-CC-03: image challenges. The Agent prepares the pictures; the node picks one,
-- seals the answer into the token and checks the visitor's answer with the kind's tolerance.
require('test.unit.lua_json')
local json = require('cjson.safe')
local crypto = require('cdn.cc.crypto')
crypto.sha256 = require('test.unit.sha256_pure')
local image = require('cdn.cc.image_challenge')
local challenge = require('cdn.cc.challenge')
local pages = require('cdn.cc.pages')

local counter = 0
local function random(n)
    counter = counter + 1
    local out = {}
    for i = 1, n do out[i] = string.char((counter * 53 + i * 17) % 256) end
    return table.concat(out)
end

local function fake_dict()
    local data = {}
    return { incr = function(_, key, by, init) data[key] = (data[key] or init) + by; return data[key] end }
end

local function pool(items)
    local files = {}
    for kind, list in pairs(items) do
        local names = {}
        for _, item in ipairs(list) do
            names[#names + 1] = item.id
            files['/pool/' .. kind .. '/' .. item.id .. '.json'] = json.encode(item)
        end
        files['/pool/' .. kind .. '/index'] = table.concat(names, '\n') .. '\n'
    end
    return files
end

local function env_with(files, now)
    return {
        now = now or 1000, dict = fake_dict(), random = random, pool_dir = '/pool',
        read_file = function(path) return files[path] end,
    }
end

local CC = { key = 'test-only-key-0123456789abcdef', digest = 'd1' }
local REQ = { site_id = '7', ip = '203.0.113.9', accept_language = 'en', back = '/p' }

local function item(kind, extra)
    local value = { id = 'a1b2c3d4e5f60718', kind = kind, answer = '1', image = 'data:image/png;base64,AAAA', width = 300, height = 150 }
    for k, v in pairs(extra or {}) do value[k] = v end
    return value
end

local function token_of(body) return body:match('name="token" value="([^"]+)"') end

describe('image challenge matching', function()
    -- R-CC-03: every kind has its own tolerance.
    it('compares captcha text without case or spaces', function()
        assert.is_true(image.matches('CAPTCHA', 'K7P2M', 'k7 p2m'))
        assert.is_false(image.matches('CAPTCHA', 'K7P2M', 'K7P2N'))
    end)
    it('accepts a slide within five pixels', function()
        assert.is_true(image.matches('SLIDE', '187', '182'))
        assert.is_true(image.matches('SLIDE', '187', '192'))
        assert.is_false(image.matches('SLIDE', '187', '193'))
        assert.is_false(image.matches('SLIDE', '187', 'abc'))
    end)
    it('accepts a rotation within ten degrees and wraps around', function()
        assert.is_true(image.matches('ROTATE', '265', '95'))
        assert.is_true(image.matches('ROTATE', '265', '105'))
        assert.is_false(image.matches('ROTATE', '265', '106'))
        assert.is_true(image.matches('ROTATE', '355', '8'))
        assert.is_true(image.matches('ROTATE', '5', '352'))
        assert.is_false(image.matches('ROTATE', '265', '-95'))
        assert.is_false(image.matches('ROTATE', '265', '455'))
    end)
    it('needs the same cells in the same order for a click', function()
        assert.is_true(image.matches('CLICK', '19,8,23', '19,8,23'))
        assert.is_false(image.matches('CLICK', '19,8,23', '8,19,23'))
        assert.is_false(image.matches('CLICK', '19,8,23', '19,8'))
        assert.is_false(image.matches('CLICK', '19,8,23', '19;8;23'))
    end)
    it('rejects non-text and oversized answers', function()
        assert.is_false(image.matches('SLIDE', '10', nil))
        assert.is_false(image.matches('SLIDE', '10', string.rep('1', 100)))
    end)
end)

describe('image pool', function()
    before_each(function() image.reset() end)

    it('returns nothing without a pool directory or an index', function()
        assert.is_nil(image.pick({ now = 1, random = random, read_file = function() return nil end }, 'CAPTCHA'))
        assert.is_nil(image.pick(env_with({}), 'CAPTCHA'))
        assert.is_nil(image.pick(env_with(pool({ CAPTCHA = { item('CAPTCHA') } })), 'NOPE'))
    end)

    it('picks an item of the right kind', function()
        local files = pool({ CAPTCHA = { item('CAPTCHA') } })
        assert.equals('a1b2c3d4e5f60718', image.pick(env_with(files), 'CAPTCHA').id)
    end)

    it('skips a file that is missing, damaged or of another kind', function()
        local good = item('CAPTCHA', { id = 'aaaaaaaaaaaaaaaa' })
        local files = pool({ CAPTCHA = { item('CAPTCHA', { id = 'bbbbbbbbbbbbbbbb' }), good } })
        files['/pool/CAPTCHA/bbbbbbbbbbbbbbbb.json'] = '{broken'
        for _ = 1, 20 do
            image.reset()
            local picked = image.pick(env_with(files), 'CAPTCHA')
            assert.is_true(picked == nil or picked.id == 'aaaaaaaaaaaaaaaa')
        end
        local wrong = pool({ SLIDE = { item('CAPTCHA', { id = 'cccccccccccccccc' }) } })
        assert.is_nil(image.pick(env_with(wrong), 'SLIDE'))
    end)

    it('stops showing an item after its use limit', function()
        local files = pool({ CAPTCHA = { item('CAPTCHA') } })
        local env = env_with(files)
        for _ = 1, image.MAX_USES do assert.is_truthy(image.pick(env, 'CAPTCHA')) end
        assert.is_nil(image.pick(env, 'CAPTCHA'))
    end)

    it('reads the index again only after its lifetime', function()
        local reads, files = 0, pool({ CAPTCHA = { item('CAPTCHA') } })
        local env = env_with(files, 1000)
        local inner = env.read_file
        env.read_file = function(path) if path:match('index$') then reads = reads + 1 end return inner(path) end
        image.pick(env, 'CAPTCHA'); image.pick(env, 'CAPTCHA')
        assert.equals(1, reads)
        env.now = 1000 + image.INDEX_SECONDS + 1
        image.pick(env, 'CAPTCHA')
        assert.equals(2, reads)
    end)
end)

describe('image challenge pages and tokens', function()
    before_each(function() image.reset() end)

    local function shown(kind, extra)
        local files = pool({ [kind] = { item(kind, extra) } })
        local env = env_with(files, 1000)
        local status, headers, body, wanted = challenge.render(env, CC, REQ, kind)
        return env, status, headers, body, wanted
    end

    it('never puts the answer in the page and does not cache it', function()
        local _, status, headers, body = shown('CAPTCHA', { answer = 'K7P2M' })
        assert.equals(503, status)
        assert.matches('no%-store', headers['Cache-Control'])
        assert.is_nil(body:find('K7P2M', 1, true))
        assert.is_nil(body:find('k7p2m', 1, true))
        assert.matches('<img', body)
        local token = token_of(body)
        assert.is_nil(token:find('K7P2M', 1, true))
        assert.is_nil(crypto.unb64url(token:match('^([^.]+)')):find('K7P2M', 1, true))
    end)

    it('verifies a right captcha answer and refuses a wrong one', function()
        local env, _, _, body = shown('CAPTCHA', { answer = 'K7P2M' })
        local token = token_of(body)
        env.now = 1003
        assert.is_true(challenge.verify(env, CC, REQ, token, 'k7p2m'))
        local ok, reason = challenge.verify(env, CC, REQ, token, 'K7P2X')
        assert.is_false(ok)
        assert.equals('ANSWER_WRONG', reason)
    end)

    it('checks slide and rotate answers with tolerance', function()
        local env, _, _, body = shown('SLIDE', { answer = '187', piece = 'data:image/png;base64,BBBB', piece_y = 40 })
        env.now = 1002
        assert.is_true(challenge.verify(env, CC, REQ, token_of(body), '184'))
        assert.is_false(challenge.verify(env, CC, REQ, token_of(body), '150'))
        local renv, _, _, rbody = shown('ROTATE', { answer = '265', width = 160, height = 160 })
        renv.now = 1002
        assert.is_true(challenge.verify(renv, CC, REQ, token_of(rbody), '100'))
        assert.is_false(challenge.verify(renv, CC, REQ, token_of(rbody), '200'))
    end)

    it('checks click cells in order', function()
        local env, _, _, body = shown('CLICK', { answer = '19,8,23', targets = { 'N', 'Y', 'L' }, width = 280, height = 160 })
        assert.matches('N Y L', body)
        env.now = 1003
        assert.is_true(challenge.verify(env, CC, REQ, token_of(body), '19,8,23'))
        assert.is_false(challenge.verify(env, CC, REQ, token_of(body), '8,19,23'))
    end)

    it('refuses an answer that comes too fast, too late, from another client or with a forged token', function()
        local env, _, _, body = shown('CAPTCHA', { answer = 'K7P2M' })
        local token = token_of(body)
        local first, reason = challenge.verify(env, CC, REQ, token, 'K7P2M')
        assert.is_false(first)
        assert.equals('TOO_FAST', reason)
        env.now = 1003
        _, reason = challenge.verify(env, CC, { site_id = '7', ip = '198.51.100.1' }, token, 'K7P2M')
        assert.equals('TOKEN_FOREIGN', reason)
        env.now = 1000 + challenge.TOKEN_SECONDS + 1
        _, reason = challenge.verify(env, CC, REQ, token, 'K7P2M')
        assert.equals('TOKEN_EXPIRED', reason)
        env.now = 1003
        -- Sealing is bound to the token: a bit flipped in the sealed answer breaks the signature.
        local forged = token:gsub('^(.)', function(c) return c == 'A' and 'B' or 'A' end)
        _, reason = challenge.verify(env, CC, REQ, forged, 'K7P2M')
        assert.equals('TOKEN_INVALID', reason)
    end)

    it('seals a different stream for every token', function()
        local files = pool({ CAPTCHA = { item('CAPTCHA', { answer = 'K7P2M' }) } })
        local env = env_with(files, 1000)
        local _, _, a = challenge.render(env, CC, REQ, 'CAPTCHA')
        local _, _, b = challenge.render(env, CC, REQ, 'CAPTCHA')
        local function sealed(body)
            local raw = crypto.unb64url(token_of(body):match('^([^.]+)'))
            return raw:match('([^|]*)$')
        end
        assert.are_not.equal(sealed(a), sealed(b))
    end)

    it('shows a weaker challenge when the pool is missing', function()
        local env = env_with({}, 1000)
        local status, _, body, wanted = challenge.render(env, CC, REQ, 'SLIDE')
        assert.equals(503, status)
        assert.equals('SLIDE', wanted)
        assert.matches('id="k"', body)
        local _, _, _, wanted_captcha = challenge.render(env, CC, REQ, 'CAPTCHA')
        assert.equals('CAPTCHA', wanted_captcha)
    end)

    it('escapes what comes from the pool', function()
        local _, _, _, body = shown('CLICK', { targets = { '<b>' }, image = 'x"><script>1</script>', width = 280, height = 160 })
        assert.is_nil(body:find('<script>1', 1, true))
        assert.is_nil(body:find('<b><b>', 1, true))
        assert.matches('<b>&lt;b&gt;</b>', body)
    end)

    it('builds a page for every kind', function()
        for _, kind in ipairs({ 'CAPTCHA', 'ROTATE', 'SLIDE', 'CLICK' }) do
            local page = pages.image(kind, 'zh', 't', '/p', '/__cdn_cc/verify', item(kind, { piece = 'p', piece_y = 10, targets = { 'A' } }))
            assert.matches('<form id="f"', page)
        end
        assert.is_nil(pages.image('JS', 'zh', 't', '/p', '/x', item('JS')))
    end)
end)
