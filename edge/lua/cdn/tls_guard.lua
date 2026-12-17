-- M7-04: protection against TLS handshake floods (防 TLS 握手攻击, §9.12). Every new handshake
-- of a client is counted per second before the certificate is chosen; above the global limit
-- the handshake is dropped, which costs the node no certificate or key work. Clients of the
-- global whitelist are never limited and those of the global blacklist never get a handshake.
-- The limit is a firewall setting; without one this phase is not even installed.
local firewall = require('cdn.cc.firewall')
local policy = require('cdn.policy')
local M = {}

-- text turns the raw client address of the connection into text for the address lists, and a
-- key for the counter: an IPv6 client is counted by its /64.
function M.text(raw)
    if type(raw) ~= 'string' then return nil end
    if #raw == 4 then
        local ip = string.format('%d.%d.%d.%d', raw:byte(1, 4))
        return ip, ip
    end
    if #raw ~= 16 then return nil end
    local groups = {}
    for i = 1, 16, 2 do groups[#groups + 1] = string.format('%x', raw:byte(i) * 256 + raw:byte(i + 1)) end
    return table.concat(groups, ':'), table.concat(groups, ':', 1, 4)
end

-- allow counts one handshake and tells whether it may go on.
function M.allow(dict, fw, ip, key, now)
    if not fw or not fw.enabled then return true end
    if firewall.whitelisted(fw, ip) then return true end
    if firewall.blacklisted(fw, ip) then return false end
    local limit = fw.tls_handshake_limit or 0
    if limit <= 0 or not dict then return true end
    local count = dict:incr('tls:' .. key .. ':' .. now, 1, 0, 2)
    return count == nil or count <= limit
end

-- hello runs in the ClientHello phase.
function M.hello()
    local fw = firewall.config(policy.value)
    if not fw then return end
    local loaded, ssl = pcall(require, 'ngx.ssl')
    if not loaded then return end
    local raw = ssl.raw_client_addr()
    local ip, key = M.text(raw)
    if not ip then return end -- an address that cannot be read is never a reason to refuse
    if not M.allow(ngx.shared.cdn_tls, fw, ip, key, math.floor(ngx.now())) then
        return ngx.exit(ngx.ERROR)
    end
end

return M
