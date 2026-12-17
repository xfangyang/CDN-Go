-- M7-02: runs a site's CC rule group on one request (R-CC-01, R-CC-02, R-CC-03).
--
-- The site's settings arrive in the node policy as `site.cc`:
--   key (cookie and token signing key), digest (changes with any CC setting),
--   whitelist_seconds, cookie_domain, group = { rules = { rule... } }
--   rule   = { id, enabled, matcher = { conditions }, filter1, filter2?, action = BLOCK|LOG,
--              match_mode = STOP|CONTINUE }
--   filter = { id, type, params = { window_seconds, allowed_failures, total_threshold, url_threshold, ... } }
--
-- env supplies the clock, the shared dict, the regex and random sources, so the engine
-- runs the same under busted and Nginx:
--   now (seconds), dict, regex(subject, pattern), crc32(text), random(n) -> n raw bytes,
--   handlers = { [filter type] = function(env, cc, req, filter) -> 'pass'|'fail'|'deny' }  (URL_AUTH, M7-03)
--   md5(text) -> hex, for URL authentication
-- 'deny' refuses this request (a 403) without banning the client; 'fail' is the filter failing.
local matcher = require('cdn.cc.matcher')
local cookie = require('cdn.cc.cookie')
local challenge = require('cdn.cc.challenge')
local window = require('cdn.cc.window')
local M = {}

local CHALLENGE_TYPES = {
    JS = true, SHIELD5 = true, CLICK = true, CLICK_SIMPLE = true, SLIDE = true, SLIDE_SIMPLE = true,
    CAPTCHA = true, ROTATE = true, REDIRECT302 = true,
}
M.CHALLENGE_TYPES = CHALLENGE_TYPES

local function scope_key(req) return cookie.scope(req.ip) end

-- RATE fails when the client sent more requests than allowed in the statistics window,
-- in total or to one URL. Both counts are always taken so a later check sees them.
local function rate(env, req, filter)
    local p = filter.params
    local base = 'rt:' .. req.site_id .. ':' .. filter.id .. ':' .. scope_key(req)
    local total = window.hit(env.dict, base, p.window_seconds, env.now)
    local url = window.hit(env.dict, base .. ':u' .. env.crc32(req.uri_path or ''), p.window_seconds, env.now)
    if p.total_threshold and p.total_threshold > 0 and total > p.total_threshold then return 'fail' end
    if p.url_threshold and p.url_threshold > 0 and url > p.url_threshold then return 'fail' end
    return 'pass'
end
M.rate = rate

-- A challenge filter passes for a client that holds a valid cookie. Without one the
-- client is shown the challenge; every request or wrong answer without proof counts
-- against the filter, and once they exceed the allowed failures (the first page view
-- is free) the filter fails. / U-094
local function challenge_filter(env, cc, req, rule, slot, filter)
    if req.proven == nil then
        req.proven = cookie.valid(cc, req.site_id, req.ip, req.cookie_header, env.now)
    end
    if req.proven then return 'pass' end
    -- A client that came back through the 302 round trip is verified now.
    if filter.type == 'REDIRECT302' and challenge.pending_valid(env, cc, req) then
        req.grant = true
        return 'pass'
    end
    local p = filter.params
    local key = 'cf:' .. req.site_id .. ':' .. rule.id .. ':' .. slot .. ':' .. scope_key(req)
    local attempts = window.hit(env.dict, key, p.window_seconds, env.now)
    if attempts > (p.allowed_failures or 0) + 1 then return 'fail' end
    return 'challenge', { type = filter.type, filter = filter, rule = rule }
end

local function run_filter(env, cc, req, rule, slot, filter)
    if filter.type == 'RATE' then return rate(env, req, filter) end
    if CHALLENGE_TYPES[filter.type] then return challenge_filter(env, cc, req, rule, slot, filter) end
    local handler = env.handlers and env.handlers[filter.type]
    -- An unknown filter fails closed: a rule must never silently stop protecting.
    if not handler then return 'fail' end
    return handler(env, cc, req, filter)
end

-- Evaluate one matched rule: filter 1, then filter 2 when filter 1 failed.
local function run_rule(env, cc, req, rule)
    local result, pending = run_filter(env, cc, req, rule, 1, rule.filter1)
    if (result == 'fail' or result == 'deny') and rule.filter2 then
        result, pending = run_filter(env, cc, req, rule, 2, rule.filter2)
    end
    return result, pending
end

-- evaluate returns a decision:
--   { kind = 'pass', logs = { ... } }
--   { kind = 'challenge', challenge = { type, filter, rule }, logs }
--   { kind = 'block', rule = rule, logs }   the client is banned
--   { kind = 'deny', rule = rule, logs }    this request is refused (403), the client is not banned
-- A LOG rule that fails only writes a log entry and the request goes on. / R-CC-01, R-CC-02
function M.evaluate(env, cc, req)
    local decision = { kind = 'pass', logs = {} }
    req.grant = false
    local rules = cc and cc.group and cc.group.rules or {}
    for _, rule in ipairs(rules) do
        if rule.enabled ~= false and matcher.matches(rule.matcher.conditions, req, env.regex) then
            local result, pending = run_rule(env, cc, req, rule)
            if result == 'challenge' then
                decision.kind, decision.challenge = 'challenge', pending
                return decision
            elseif result == 'fail' or result == 'deny' then
                if rule.action == 'BLOCK' then
                    decision.kind, decision.rule = result == 'deny' and 'deny' or 'block', rule
                    return decision
                end
                decision.logs[#decision.logs + 1] = { rule_id = rule.id, filter_id = rule.filter1.id }
            end
            if rule.match_mode == 'STOP' then break end
        end
    end
    -- grant: the request earned a verification cookie in this very request (302 challenge).
    decision.grant = req.grant
    return decision
end

-- verify handles a challenge submission: on a correct answer it returns the signed
-- cookie to set; on a wrong one the caller redirects back and the next request counts
-- as a failed attempt. / R-CC-03
function M.verify(env, cc, req, token, answer)
    local ok, reason = challenge.verify(env, cc, req, token, answer)
    if not ok then return nil, reason end
    local value, seconds = cookie.issue(cc, req.site_id, req.ip, env.now)
    return cookie.header(value, seconds, { domain = cc.cookie_domain, hosts = req.site_hosts, secure = req.secure }), reason
end

return M
