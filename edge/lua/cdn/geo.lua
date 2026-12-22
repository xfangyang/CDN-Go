-- M8 (R-CC-06, R-STAT-06): country, province, city and carrier of a client address, from the ip2region
-- xdb (structure 3.0, IPv4). The master process reads the file once, because workers cannot read the
-- root-only runtime, and every lookup is a binary search in memory. What the database does not know
-- stays empty here and is shown as 未知; nothing is guessed. IPv6 addresses are unknown.
local M = {}

local HEADER, INDEX, ENTRY = 256, 256 * 256 * 8, 14
local data

local function u16(s, at)
    local a, b = s:byte(at + 1, at + 2)
    return a + b * 256
end

local function u32(s, at)
    local a, b, c, d = s:byte(at + 1, at + 4)
    return a + b * 256 + c * 65536 + d * 16777216
end

-- use takes the content of an xdb file; anything else is refused and lookups stay unknown.
function M.use(content)
    data = nil
    if type(content) ~= 'string' or #content < HEADER + INDEX then return false end
    if u16(content, 0) ~= 3 or u16(content, 16) ~= 4 then return false end
    data = content
    return true
end

function M.load(path)
    local file = io.open(path, 'rb')
    if not file then return false end
    local content = file:read('*a')
    file:close()
    return M.use(content)
end

local function octets(ip)
    if type(ip) ~= 'string' then return nil end
    local a, b, c, d = ip:gsub('^::[fF][fF][fF][fF]:', ''):match('^(%d+)%.(%d+)%.(%d+)%.(%d+)$')
    a, b, c, d = tonumber(a), tonumber(b), tonumber(c), tonumber(d)
    if not d or a > 255 or b > 255 or c > 255 or d > 255 then return nil end
    return a, b, c, d
end

-- region is the raw record "country|province|city|carrier|code" of an address.
function M.region(ip)
    local a, b, c, d = octets(ip)
    if not data or not a then return nil end
    local at = HEADER + (a * 256 + b) * 8
    local first, last = u32(data, at), u32(data, at + 4)
    if first == 0 or last == 0 then return nil end
    local address = a * 16777216 + b * 65536 + c * 256 + d
    local low, high = 0, (last - first) / ENTRY
    while low <= high do
        local middle = math.floor((low + high) / 2)
        local entry = first + middle * ENTRY
        if address < u32(data, entry) then
            high = middle - 1
        elseif address > u32(data, entry + 4) then
            low = middle + 1
        else
            local length, start = u16(data, entry + 8), u32(data, entry + 10)
            if length == 0 then return nil end
            return data:sub(start + 1, start + length)
        end
    end
    return nil
end

local function known(value)
    if value == nil or value == '' or value == '0' or value == 'Reserved' then return nil end
    return value
end

-- lookup gives {country, province, city, isp}; country is the two-letter code that rule conditions use.
function M.lookup(ip)
    local region = M.region(ip)
    if not region then return {} end
    local _, province, city, isp, code = region:match('^([^|]*)|([^|]*)|([^|]*)|([^|]*)|([^|]*)$')
    return {
        country = code and code:match('^%u%u$') and code or nil,
        province = known(province), city = known(city), isp = known(isp),
    }
end

-- attach looks the client of this request up once and keeps it for the rules and the log.
function M.attach(ip)
    local found = ngx.ctx.cdn_geo
    if not found then
        found = M.lookup(ip)
        ngx.ctx.cdn_geo = found
    end
    return found
end

return M
