-- M7-02: the signed verification cookie (R-CC-03) and its shared domain (R-CC-04).
-- The cookie proves a client passed a challenge. It is bound to the client address,
-- the site and the digest of the site's CC settings, so editing the settings
-- invalidates every cookie already issued, and it expires with the whitelist time.
local crypto = require('cdn.cc.crypto')
local M = {}

M.NAME = '__cdn_cc'
-- R-CC-03: the global temporary whitelist time is 600 to 604800 seconds.
M.MIN_SECONDS, M.MAX_SECONDS = 600, 604800

-- scope is the address a cookie is tied to: the full IPv4 address, or the /64 of an
-- IPv6 address because a client rotates the rest of it.
function M.scope(ip)
    if type(ip) ~= 'string' then return '' end
    if not ip:find(':', 1, true) then return ip end
    local bytes = require('cdn.cc.matcher').parse_ip(ip)
    if not bytes then return ip end
    if #bytes == 4 then return ip end
    return 'v6:' .. crypto.hex(bytes:sub(1, 8))
end

local function mac(cc, site_id, scope, expires)
    return crypto.b64url(crypto.hmac_sha256(cc.key, table.concat({
        'v1', tostring(site_id), scope, tostring(expires), cc.digest }, '|')))
end

-- issue returns the cookie value and its lifetime in seconds.
function M.issue(cc, site_id, ip, now)
    local seconds = math.min(math.max(cc.whitelist_seconds or M.MIN_SECONDS, M.MIN_SECONDS), M.MAX_SECONDS)
    local expires = math.floor(now) + seconds
    return table.concat({ 'v1', expires, mac(cc, site_id, M.scope(ip), expires) }, '.'), seconds
end

-- read finds the cookie in a Cookie request header.
function M.read(header, wanted)
    if type(header) ~= 'string' then return nil end
    for pair in header:gmatch('[^;]+') do
        local name, value = pair:match('^%s*([^=%s]+)%s*=%s*(.-)%s*$')
        if name == (wanted or M.NAME) then return value end
    end
    return nil
end

-- valid reports whether the request's cookie is current and belongs to this client.
function M.valid(cc, site_id, ip, header, now)
    local value = M.read(header)
    if not value then return false end
    local version, expires, tag = value:match('^(v1)%.(%d+)%.([%w_-]+)$')
    expires = tonumber(expires)
    if not version or not expires or expires <= now then return false end
    return crypto.equal(tag, mac(cc, site_id, M.scope(ip), expires))
end

-- domain_allowed (R-CC-04): the shared domain must be a parent of every site host and
-- is never a bare top-level label. The public-suffix check runs when the master saves
-- the setting; this keeps a hand-edited policy from sharing across unrelated sites.
function M.domain_allowed(domain, hosts)
    if type(domain) ~= 'string' or domain == '' then return false end
    if domain ~= domain:lower() or not domain:find('.', 1, true) or domain:find('[^a-z0-9.-]')
        or domain:sub(1, 1) == '.' or domain:sub(-1) == '.' or domain:find('..', 1, true) then
        return false
    end
    for _, host in ipairs(hosts or {}) do
        local name = host:gsub('^%*%.', '')
        if name ~= domain and name:sub(-#domain - 1) ~= '.' .. domain then return false end
    end
    return #(hosts or {}) > 0
end

-- header builds the Set-Cookie value. The domain attribute is added only when the
-- site has a valid shared domain; otherwise the cookie is host-only.
function M.header(value, seconds, opts)
    local parts = { M.NAME .. '=' .. value, 'Max-Age=' .. seconds, 'Path=/', 'HttpOnly', 'SameSite=Lax' }
    if opts and opts.secure then parts[#parts + 1] = 'Secure' end
    if opts and opts.domain and M.domain_allowed(opts.domain, opts.hosts) then
        parts[#parts + 1] = 'Domain=' .. opts.domain
    end
    return table.concat(parts, '; ')
end

return M
