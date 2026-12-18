-- M7-04: the node's 防火墙配置 (§9.12 全局 CC 配置). The master sends the resolved values in
-- the policy's `firewall.cc` section when an operator configured them; without it nothing here
-- applies and the CC rules of each site run as before.
--   enabled             master switch of CC (ACL is not affected)
--   ban_seconds         how long a banned client stays banned when the site sets no time
--   whitelist_seconds   how long a verified client stays verified when the site sets no time
--   block_mode          PAGE | DROP | IPSET, the default way a ban is carried out
--   whitelist/blacklist parsed lists of addresses and ranges (全局白名单、全局黑名单)
-- / R-CC-02
local iplist = require('cdn.cc.iplist')
local cookie = require('cdn.cc.cookie')
local M = {}

M.DEFAULT_BAN_SECONDS = 360

-- config returns the firewall settings of the loaded policy, with the lists compiled once.
function M.config(policy)
    local section = policy and policy.firewall and policy.firewall.cc
    if type(section) ~= 'table' then return nil end
    if not section.compiled then
        section.compiled = { whitelist = iplist.compile(section.whitelist), blacklist = iplist.compile(section.blacklist) }
    end
    return section
end

function M.whitelisted(fw, ip) return fw ~= nil and iplist.has(fw.compiled.whitelist, ip) end
function M.blacklisted(fw, ip) return fw ~= nil and iplist.has(fw.compiled.blacklist, ip) end

-- ban_seconds picks how long a ban lasts: the site's own time, else the global one.
function M.ban_seconds(fw, cc)
    return (cc and cc.ban_seconds) or (fw and fw.ban_seconds) or M.DEFAULT_BAN_SECONDS
end

local function ban_key(site_id, ip) return 'ban:' .. tostring(site_id) .. ':' .. cookie.scope(ip) end

-- ban remembers a banned client of a site for `seconds`, so later requests are refused at once
-- without running the rules again. The rule that caused it is kept for the logs.
function M.ban(dict, site_id, ip, seconds, rule_id)
    return dict:set(ban_key(site_id, ip), tostring(rule_id or '-'), seconds)
end

-- banned returns the id of the rule that banned the client ('-' for none), or nil when the client is free.
function M.banned(dict, site_id, ip)
    return dict:get(ban_key(site_id, ip))
end

-- unban lifts a ban early (an unblock task). / M7-07
function M.unban(dict, site_id, ip)
    dict:delete(ban_key(site_id, ip))
end

-- 自动切换 IPSET: when more than `auto_ipset_threshold` clients are banned within a minute, new
-- bans are also handed to the kernel for AUTO_IPSET_SECONDS.
M.AUTO_IPSET_SECONDS = 300
M.MAX_EVENTS = 2000
local AUTO_KEY = 'ipset:auto'

-- ipset_active tells whether bans are currently also carried out in the kernel.
function M.ipset_active(dict, fw)
    if not fw then return false end
    if fw.block_mode == 'IPSET' then return true end
    return dict ~= nil and dict:get(AUTO_KEY) ~= nil
end

-- effective_block_mode is how the refused request itself is answered: the site's own choice, else
-- the global default; IPSET drops later packets in the kernel and the request gets the page.
function M.effective_block_mode(fw, cc)
    if cc and cc.block_mode then return cc.block_mode end
    if fw and fw.block_mode == 'DROP' then return 'DROP' end
    return 'PAGE'
end

-- network is the address a ban covers, written for the kernel: the IPv4 address, or the /64 of an IPv6 one.
function M.network(ip)
    local bytes = require('cdn.cc.matcher').parse_ip(ip)
    if not bytes or #bytes == 4 then return ip end
    local groups = {}
    for i = 1, 8, 2 do groups[#groups + 1] = string.format('%x', bytes:byte(i) * 256 + bytes:byte(i + 1)) end
    return table.concat(groups, ':') .. '::/64'
end

local function enqueue(dict, event)
    local length = dict:rpush('ban_events', event)
    if length and length > M.MAX_EVENTS then dict:lpop('ban_events') end
end

-- punish bans a client and queues the ban for the Agent, which reports every ban to the master
-- (the 拉黑日志 and the current-ban list, M7-07) and puts the ones marked `kernel` into the
-- kernel set. The number of bans per minute drives the automatic switch to IPSET.
function M.punish(dict, fw, site_id, ip, seconds, rule_id, now)
    M.ban(dict, site_id, ip, seconds, rule_id)
    if fw then
        local threshold = fw.auto_ipset_threshold or 0
        if threshold > 0 then
            local key = 'banrate:' .. tostring(math.floor(now / 60))
            local count = dict:incr(key, 1, 0, 120)
            if count and count > threshold and not dict:get(AUTO_KEY) then
                dict:set(AUTO_KEY, '1', M.AUTO_IPSET_SECONDS)
            end
        end
    end
    local kernel = M.ipset_active(dict, fw) and 1 or 0
    enqueue(dict, table.concat({ M.network(ip), seconds, tostring(site_id), tostring(rule_id or '-'), now, ip, kernel }, '|'))
end

-- drain returns up to `limit` queued bans, oldest first:
-- {network, seconds, site, rule, at, ip, kernel}. `kernel` tells the Agent to also install the ban
-- in the kernel set.
function M.drain(dict, limit)
    local out = {}
    for _ = 1, limit do
        local item = dict:lpop('ban_events')
        if not item then break end
        local network, seconds, site, rule, at, ip, kernel =
            item:match('^([^|]+)|(%d+)|([^|]*)|([^|]*)|(%d+)|([^|]+)|([01])$')
        if network then
            out[#out + 1] = { network = network, seconds = tonumber(seconds), site = site, rule = rule,
                at = tonumber(at), ip = ip, kernel = kernel == '1' }
        end
    end
    return out
end

return M
