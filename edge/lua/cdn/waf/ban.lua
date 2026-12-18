-- M7-09 / §9.14 攻击自动封禁: the same address blocked `threshold` times within `window_seconds` is
-- banned for `ban_seconds`. The ban is the CC ban: one table, the block modes, the kernel set and
-- the report to the master; only the rule reference `waf:auto` tells them apart (the master files
-- it under the WAF reason). Only blocks count: observed hits never do. / R-WAF-03
local window = require('cdn.cc.window')
local firewall = require('cdn.cc.firewall')

local M = {}

M.RULE = 'waf:auto'

local function key(site_id, ip) return 'wafban:' .. tostring(site_id) .. ':' .. firewall.network(ip) end

-- refused reports whether the address is banned on the site (by this setting or by CC).
function M.refused(dict, site_id, ip)
    return firewall.banned(dict, site_id, ip) ~= nil
end

-- record counts one block and bans the address when the threshold is reached. Returns true when it did.
function M.record(dict, fw, site_id, ip, auto_ban, now)
    if not auto_ban or not auto_ban.enabled or not ip or ip == '' then return false end
    local name = key(site_id, ip)
    local count = window.hit(dict, name, auto_ban.window_seconds, now)
    if count < auto_ban.threshold then return false end
    firewall.punish(dict, fw, site_id, ip, auto_ban.ban_seconds, M.RULE, now)
    -- A ban that ends must not be followed by a ban on the first block, from counts that outlived it.
    window.reset(dict, name, auto_ban.window_seconds, now)
    return true
end

return M
