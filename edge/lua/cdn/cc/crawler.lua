-- M7-04 / R-CC-08: search engine crawlers are let through (or refused) only after the Agent has
-- verified the address: reverse DNS to a name of the engine, then forward DNS back to the same
-- address. A client that merely claims to be a crawler in its User-Agent is a normal client until
-- then. Results are kept for 24 hours; the node asks the Agent through a short queue.
local M = {}

-- The names are the engines of the site settings; `domains` are checked by the Agent.
M.ENGINES = {
    google = { 'googlebot', 'google-inspectiontool', 'adsbot-google' },
    bing = { 'bingbot', 'adidxbot', 'bingpreview' },
    baidu = { 'baiduspider' },
    sogou = { 'sogou web spider', 'sogou spider', 'sogou' },
    qihoo360 = { '360spider', 'haosouspider' },
    shenma = { 'yisouspider' },
}

M.TTL = 86400
M.PENDING_SECONDS = 120
M.MAX_QUEUE = 500

-- claimed returns the engine a User-Agent says it is, or nil.
function M.claimed(ua)
    if type(ua) ~= 'string' or ua == '' then return nil end
    local lower = ua:lower()
    for engine, needles in pairs(M.ENGINES) do
        for _, needle in ipairs(needles) do
            if lower:find(needle, 1, true) then return engine end
        end
    end
    return nil
end

local function key(engine, ip) return 'crawler:' .. engine .. ':' .. ip end

-- status is 'verified', 'rejected' (the address is not the engine's) or 'unknown' (not asked yet,
-- or the answer is pending).
function M.status(dict, engine, ip)
    local value = dict:get(key(engine, ip))
    if value == '1' then return 'verified' end
    if value == '0' then return 'rejected' end
    return 'unknown'
end

-- request asks the Agent to verify an address once for a while.
function M.request(dict, engine, ip)
    local marker = 'crawlerq:' .. engine .. ':' .. ip
    if dict:get(marker) then return end
    dict:set(marker, '1', M.PENDING_SECONDS)
    local length = dict:rpush('crawler_events', engine .. '|' .. ip)
    if length and length > M.MAX_QUEUE then dict:lpop('crawler_events') end
end

-- drain returns up to `limit` waiting questions {engine, ip}.
function M.drain(dict, limit)
    local out = {}
    for _ = 1, limit do
        local item = dict:lpop('crawler_events')
        if not item then break end
        local engine, ip = item:match('^([%w]+)|(.+)$')
        if engine and M.ENGINES[engine] then out[#out + 1] = { engine = engine, ip = ip } end
    end
    return out
end

-- record keeps the Agent's answer for 24 hours.
function M.record(dict, engine, ip, verified)
    if not M.ENGINES[engine] or type(ip) ~= 'string' or not require('cdn.cc.matcher').parse_ip(ip) then
        return false
    end
    dict:set(key(engine, ip), verified and '1' or '0', M.TTL)
    return true
end

return M
