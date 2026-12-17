-- M7-02: challenge tokens and the simple (no image) challenge types. A token is signed
-- and bound to the client address, the site and the challenge type; it carries only a
-- hash of the expected answer, so the page never reveals it. Verifying a token yields a
-- cookie (cdn.cc.cookie). Image challenges (验证码、旋转图片、滑动验证、点击验证) build
-- on the same token and are added by cdn.cc.image_challenge. / §9.12, R-CC-03
local crypto = require('cdn.cc.crypto')
local cookie = require('cdn.cc.cookie')
local pages = require('cdn.cc.pages')
local image = require('cdn.cc.image_challenge')
local bit = require('bit')
local M = {}

M.ENDPOINT = '/__cdn_cc/verify'
-- A token is good for five minutes: long enough to solve a puzzle, short enough that
-- a leaked page is of no use.
M.TOKEN_SECONDS = 300

-- Types answered without an image, with the page builder and the earliest second a
-- human could answer: a browser that submits sooner did not run the page.
local SIMPLE = {
    JS = { page = 'js', min_delay = 0 },
    SHIELD5 = { page = 'shield5', min_delay = 5 },
    CLICK_SIMPLE = { page = 'click_simple', min_delay = 1 },
    SLIDE_SIMPLE = { page = 'slide_simple', min_delay = 1 },
}
M.SIMPLE = SIMPLE

local function hex_nonce(random)
    return crypto.hex(random(8))
end

local function answer_hash(cc, nonce, answer)
    return crypto.b64url(crypto.hmac_sha256(cc.key, 'ans|' .. nonce .. '|' .. tostring(answer))):sub(1, 22)
end

-- sign builds "payload.mac" where payload is b64url of the |-joined fields.
local function sign(cc, fields)
    local payload = crypto.b64url(table.concat(fields, '|'))
    return payload .. '.' .. crypto.b64url(crypto.hmac_sha256(cc.key, 'tok|' .. payload))
end

-- open returns the fields of a genuine token, or nil.
local function open(cc, token)
    if type(token) ~= 'string' or #token > 512 then return nil end
    local payload, tag = token:match('^([%w_-]+)%.([%w_-]+)$')
    if not payload then return nil end
    if not crypto.equal(tag, crypto.b64url(crypto.hmac_sha256(cc.key, 'tok|' .. payload))) then return nil end
    local raw = crypto.unb64url(payload)
    if not raw then return nil end
    local fields = {}
    for part in (raw .. '|'):gmatch('([^|]*)|') do fields[#fields + 1] = part end
    if fields[1] ~= 't1' or #fields ~= 7 then return nil end
    return {
        site = fields[2], scope = fields[3], type = fields[4], issued = (tonumber(fields[5]) or 0) / 1000,
        nonce = fields[6], answer = fields[7],
    }
end
M.open = open

-- issue makes a token for an expected answer.
function M.issue(env, cc, req, challenge_type, answer)
    local nonce = hex_nonce(env.random)
    return sign(cc, { 't1', tostring(req.site_id), cookie.scope(req.ip), challenge_type, tostring(math.floor(env.now * 1000)), nonce,
        answer_hash(cc, nonce, answer) })
end

-- simple_spec picks the secret values of a simple challenge.
local function simple_spec(env, challenge_type)
    local bytes = env.random(8)
    local function word(i) return crypto.hex(bytes:sub(i, i)) end
    if challenge_type == 'JS' then
        local a, b, c = 100 + bytes:byte(1), 100 + bytes:byte(2), bytes:byte(3) * 7
        return { a = a, b = b, c = c }, tostring(a * b + c)
    elseif challenge_type == 'SHIELD5' then
        return { seconds = 5, answer = 'shield' .. word(1) .. word(2) }, nil
    end
    return { answer = challenge_type:lower() .. word(1) .. word(2) .. word(3) }, nil
end

-- Answers that need a tolerance (a position, an angle) cannot be compared as hashes, so
-- the token carries them sealed: XOR with a stream only the key holder can derive from the
-- token's own nonce. The page never sees the answer, and a token cannot be edited.
local function stream(cc, nonce) return crypto.hmac_sha256(cc.key, 'seal|' .. nonce) end

local function seal(cc, nonce, plain)
    local key, out = stream(cc, nonce), {}
    assert(#plain <= #key, 'CC_ANSWER_TOO_LONG')
    for i = 1, #plain do out[i] = string.char(bit.bxor(plain:byte(i), key:byte(i))) end
    return crypto.b64url(table.concat(out))
end

local function unseal(cc, nonce, sealed)
    local raw = crypto.unb64url(sealed)
    local key = stream(cc, nonce)
    if not raw or #raw > #key or #raw == 0 then return nil end
    local out = {}
    for i = 1, #raw do out[i] = string.char(bit.bxor(raw:byte(i), key:byte(i))) end
    return table.concat(out)
end

-- When the node has no prepared pictures, a weaker challenge is better than locking every
-- visitor out; the caller logs it so the operator sees the pool is missing.
local DEGRADE = { CAPTCHA = 'SHIELD5', ROTATE = 'SHIELD5', SLIDE = 'SLIDE_SIMPLE', CLICK = 'CLICK_SIMPLE' }
M.DEGRADE = DEGRADE

local HEADERS = {
    ['Content-Type'] = 'text/html; charset=utf-8',
    ['Cache-Control'] = 'no-store, private',
    ['X-Robots-Tag'] = 'noindex',
}

local function render_image(env, cc, req, challenge_type)
    local item = image.pick(env, challenge_type)
    if not item then
        local status, headers, body = M.render(env, cc, req, DEGRADE[challenge_type])
        return status, headers, body, challenge_type
    end
    local nonce = hex_nonce(env.random)
    local token = sign(cc, { 't1', tostring(req.site_id), cookie.scope(req.ip), challenge_type, tostring(math.floor(env.now * 1000)),
        nonce, seal(cc, nonce, item.answer) })
    local lang = pages.language(req.accept_language)
    return 503, HEADERS, pages.image(challenge_type, lang, token, req.back or '/', M.ENDPOINT, item)
end

-- render builds the response of a challenge: status, headers and body. A third result
-- names the type that was wanted when a weaker one was shown instead.
function M.render(env, cc, req, challenge_type)
    if image.KINDS[challenge_type] then
        return render_image(env, cc, req, challenge_type)
    end
    local def = SIMPLE[challenge_type]
    if not def then return nil, 'UNSUPPORTED' end
    local spec, expected = simple_spec(env, challenge_type)
    expected = expected or spec.answer
    local token = M.issue(env, cc, req, challenge_type, expected)
    local lang = pages.language(req.accept_language)
    local body = pages[def.page](lang, token, req.back or '/', M.ENDPOINT, spec)
    -- 503 keeps the page out of caches and tells crawlers the content is not there yet.
    return 503, HEADERS, body
end

-- The 302 challenge: the first request is redirected to the same URL with a short-lived
-- cookie; a client that keeps cookies comes back with it and is verified, a script
-- without a cookie jar loops until it runs out of allowed failures.
M.PENDING_NAME = '__cdn_cc_p'
M.PENDING_SECONDS = 60

function M.pending_header(env, cc, req)
    local token = M.issue(env, cc, req, 'REDIRECT302', '302')
    return (cookie.header(token, M.PENDING_SECONDS, { secure = req.secure }):gsub('^' .. cookie.NAME, M.PENDING_NAME))
end

-- pending_valid reports whether the request carries a genuine pending cookie for this client.
function M.pending_valid(env, cc, req)
    local token = cookie.read(req.cookie_header, M.PENDING_NAME)
    if not token then return false end
    local fields = open(cc, token)
    if not fields or fields.type ~= 'REDIRECT302' then return false end
    local ok = M.verify(env, cc, req, token, '302')
    return ok and (env.now - fields.issued) <= M.PENDING_SECONDS
end

-- back_target accepts only a local absolute path, never another site or a scheme-relative URL.
function M.back_target(value)
    if type(value) ~= 'string' or #value > 2048 or value:sub(1, 1) ~= '/' or value:sub(1, 2) == '//'
        or value:find('[%c\\]') or value:sub(1, #M.ENDPOINT) == M.ENDPOINT then
        return '/'
    end
    return value
end

-- verify checks a submitted token and answer. It returns true, or false and a reason.
function M.verify(env, cc, req, token, answer)
    local fields = open(cc, token)
    if not fields then return false, 'TOKEN_INVALID' end
    if fields.site ~= tostring(req.site_id) or fields.scope ~= cookie.scope(req.ip) then return false, 'TOKEN_FOREIGN' end
    local age = env.now - (fields.issued or 0)
    if age < 0 or age > M.TOKEN_SECONDS then return false, 'TOKEN_EXPIRED' end
    local def = SIMPLE[fields.type]
    if def and age < def.min_delay then return false, 'TOO_FAST' end
    if image.KINDS[fields.type] then
        if age < image.MIN_DELAY[fields.type] then return false, 'TOO_FAST' end
        local expected = unseal(cc, fields.nonce, fields.answer)
        if not expected or not image.matches(fields.type, expected, answer) then return false, 'ANSWER_WRONG' end
        return true, fields.type
    end
    local expected = fields.answer
    if type(answer) ~= 'string' or #answer > 256
        or not crypto.equal(answer_hash(cc, fields.nonce, answer), expected) then
        return false, 'ANSWER_WRONG'
    end
    return true, fields.type
end

return M
