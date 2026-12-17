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

-- effective_block_mode is how the refused request itself is answered: the site's own choice, else
-- the global default; IPSET drops later packets in the kernel and the request gets the page.
function M.effective_block_mode(fw, cc)
    if cc and cc.block_mode then return cc.block_mode end
    if fw and fw.block_mode == 'DROP' then return 'DROP' end
    return 'PAGE'
end

return M
