-- M7-03: URL authentication (URL 鉴权), the URL_AUTH filter of a CC rule. A request must
-- carry a signature made with the site's secret:
--   mode A: ?sign=<md5hex>&t=<unix seconds>          md5(secret .. uri .. t [.. ip])
--   mode B: ?sign=<t>-<rand>-<uid>-<md5hex>          md5(uri-t-rand-uid-secret [-ip]), uid is always 0
-- uri is the request path without its query string, in lower case. With IP authentication
-- the client address is part of the signed text. A signature is good for max_skew_seconds
-- either side of its timestamp and, when max_uses > 0, for that many requests. / §9.12
local window = require('cdn.cc.window')
local cookie = require('cdn.cc.cookie')
local crypto = require('cdn.cc.crypto')
local M = {}

local function text(args, name)
    local value = args and args[name]
    if type(value) == 'string' then return value end
    return nil
end

-- signed_text builds what is hashed, and the timestamp it carries; nil when the request has no usable signature.
local function parse(filter, req)
    local p = filter.params
    local sign = text(req.args, p.sign_param or 'sign')
    if not sign or sign == '' or #sign > 160 then return nil, 'SIGN_MISSING' end
    local uri = (req.uri_path or ''):lower()
    local suffix = p.ip_auth and ('-' .. tostring(req.ip or '')) or ''
    if p.mode == 'A' then
        local stamp = text(req.args, p.time_param or 't')
        if not stamp or not stamp:match('^%d+$') or #stamp > 12 then return nil, 'TIME_INVALID' end
        if not sign:match('^%x+$') or #sign ~= 32 then return nil, 'SIGN_INVALID' end
        return { hash = sign:lower(), stamp = tonumber(stamp), source = p.secret .. uri .. stamp .. (p.ip_auth and tostring(req.ip or '') or ''),
            sign = sign:lower() }
    end
    local stamp, rand, uid, hash = sign:match('^(%d+)%-(%w+)%-(%d+)%-(%x+)$')
    if not stamp or #stamp > 12 or #hash ~= 32 or #rand > 64 then return nil, 'SIGN_INVALID' end
    if uid ~= '0' then return nil, 'SIGN_INVALID' end
    return { hash = hash:lower(), stamp = tonumber(stamp), sign = sign:lower(),
        source = uri .. '-' .. stamp .. '-' .. rand .. '-' .. uid .. '-' .. p.secret .. suffix }
end

-- check reports whether the request carries a good signature: true, or false and a reason.
-- A good signature is counted against max_uses here.
function M.check(env, filter, req)
    local p = filter.params
    if type(p.secret) ~= 'string' or p.secret == '' or (p.mode ~= 'A' and p.mode ~= 'B') then return false, 'NO_SECRET' end
    local parsed, reason = parse(filter, req)
    if not parsed then return false, reason end
    if not crypto.equal(env.md5(parsed.source), parsed.hash) then return false, 'SIGN_WRONG' end
    if math.abs(env.now - parsed.stamp) > (p.max_skew_seconds or 0) then return false, 'EXPIRED' end
    if (p.max_uses or 0) > 0 then
        -- The counter outlives the signature, which is dead once it is older than the skew either way.
        local key = 'ua:' .. req.site_id .. ':' .. tostring(filter.id) .. ':' .. parsed.sign
        local uses = env.dict:incr(key, 1, 0, 2 * p.max_skew_seconds + 60)
        if not uses then return false, 'COUNTER_UNAVAILABLE' end
        if uses > p.max_uses then return false, 'USES_EXHAUSTED' end
    end
    return true
end

-- handle is the engine's handler for URL_AUTH. A bad signature always refuses the request
-- ('deny', a 403); once a client has failed more often than allowed within the window the
-- filter 'fail's, which the rule turns into a ban. The first allowed failures are tolerated
-- only in the sense that they are not banned: the request itself is never let through.
function M.handle(env, _, req, filter)
    local ok, reason = M.check(env, filter, req)
    if ok then return 'pass' end
    local p = filter.params
    local key = 'uf:' .. req.site_id .. ':' .. tostring(filter.id) .. ':' .. cookie.scope(req.ip)
    local failures = window.hit(env.dict, key, p.window_seconds, env.now)
    if failures > (p.allowed_failures or 0) then return 'fail', reason end
    return 'deny', reason
end

-- names lists the query parameters that carry signatures in any group a site can be under
-- (its own and the one it switches to), for reading them and for leaving them out of the
-- logs. The answer is kept on the policy table. / "日志中不记录密钥和带签名的查询串"
function M.names(cc)
    if cc.url_auth_names then return cc.url_auth_names end
    local names, seen = {}, {}
    local function add(group)
        for _, rule in ipairs(group and group.rules or {}) do
            for _, filter in ipairs({ rule.filter1, rule.filter2 or false }) do
                if filter and filter.type == 'URL_AUTH' then
                    for _, name in ipairs({ filter.params.sign_param or 'sign', filter.params.time_param or false }) do
                        if name and not seen[name] then seen[name] = true; names[#names + 1] = name end
                    end
                end
            end
        end
    end
    add(cc.group)
    add(cc.switch and cc.switch.group)
    cc.url_auth_names = names
    return names
end

return M
