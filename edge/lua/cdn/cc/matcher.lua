-- M7-02: request condition matching shared by CC matchers and ACL rules (§9.12, §9.13).
-- Pure functions: the request facts and the regex backend are passed in, so busted
-- can run them without Nginx. The Go reference is biz.MatchACLConditions and both
-- are held to edge/test/fixtures/cc-conditions.json. / R-ACL-01, R-CC-01
local M = {}

local bit = require('bit')

-- Several values mean "any of" for a positive operator and "none of" for a negated one.
local NEGATED = { ne = true, not_contains = true, not_regex = true, not_in_cidr = true }

-- parse_ip returns the address as 4 or 16 raw bytes; an IPv4-mapped IPv6 address is
-- unmapped to its IPv4 form so one CIDR list serves both.
local function parse_v4(text)
    local a, b, c, d = text:match('^(%d+)%.(%d+)%.(%d+)%.(%d+)$')
    if not a then return nil end
    local parts = { tonumber(a), tonumber(b), tonumber(c), tonumber(d) }
    for _, n in ipairs(parts) do
        if n > 255 then return nil end
    end
    return string.char(parts[1], parts[2], parts[3], parts[4])
end

local function parse_v6(text)
    if text:find('[^%x:%.]') or text:find(':::', 1, true) then return nil end
    local head, tail = text, nil
    local double = text:find('::', 1, true)
    if double then
        if text:find('::', double + 1, true) then return nil end
        head, tail = text:sub(1, double - 1), text:sub(double + 2)
    end
    local function groups(part)
        local out = {}
        if part == '' then return out end
        for piece in (part .. ':'):gmatch('([^:]*):') do out[#out + 1] = piece end
        -- A trailing dotted quad stands for two groups.
        local last = out[#out]
        if last and last:find('.', 1, true) then
            local v4 = parse_v4(last)
            if not v4 then return nil end
            out[#out] = string.format('%x', v4:byte(1) * 256 + v4:byte(2))
            out[#out + 1] = string.format('%x', v4:byte(3) * 256 + v4:byte(4))
        end
        return out
    end
    local first = groups(head)
    local second = tail and groups(tail) or {}
    if not first or not second then return nil end
    local missing = 8 - #first - #second
    if (double and missing < 1) or (not double and missing ~= 0) then return nil end
    local words = {}
    for _, g in ipairs(first) do words[#words + 1] = g end
    for _ = 1, double and missing or 0 do words[#words + 1] = '0' end
    for _, g in ipairs(second) do words[#words + 1] = g end
    local bytes = {}
    for _, g in ipairs(words) do
        if #g < 1 or #g > 4 then return nil end
        local n = tonumber(g, 16)
        bytes[#bytes + 1] = string.char(math.floor(n / 256), n % 256)
    end
    return table.concat(bytes)
end

local function parse_ip(text)
    if type(text) ~= 'string' or text == '' then return nil end
    local v4 = parse_v4(text)
    if v4 then return v4 end
    local v6 = parse_v6(text)
    if v6 and v6:sub(1, 12) == '\0\0\0\0\0\0\0\0\0\0\255\255' then return v6:sub(13) end
    return v6
end
M.parse_ip = parse_ip

-- in_prefix reports whether address bytes fall inside address/bits.
local function in_prefix(addr, base, bits)
    if #addr ~= #base then return false end
    local whole = math.floor(bits / 8)
    if addr:sub(1, whole) ~= base:sub(1, whole) then return false end
    local rest = bits % 8
    if rest == 0 then return true end
    local mask = bit.band(bit.lshift(0xff, 8 - rest), 0xff)
    return bit.band(addr:byte(whole + 1), mask) == bit.band(base:byte(whole + 1), mask)
end

-- cidr returns base bytes and prefix length; a bare address is a full-length prefix.
local function cidr(text)
    local address, bits = text:match('^([^/]+)/(%d+)$')
    local base = parse_ip(address or text)
    if not base then return nil end
    local maximum = #base * 8
    if not address then return base, maximum end
    bits = tonumber(bits)
    -- An IPv4-mapped prefix such as ::ffff:10.0.0.0/104 counts from the IPv4 part.
    if #base == 4 and address:find(':', 1, true) then bits = bits - 96 end
    if bits < 0 or bits > maximum then return nil end
    return base, bits
end
M.cidr = cidr
M.in_prefix = in_prefix

local function lower(value) return value and value:lower() or '' end
local function upper(value) return value and value:upper() or '' end

-- value reads the request fact a condition tests, normalised like the Go reference.
local function value(condition, request)
    local field = condition.field
    if field == 'ip' then return request.ip or ''
    elseif field == 'host' then return lower(request.host)
    elseif field == 'uri' then return request.uri or ''
    elseif field == 'uri_path' then return request.uri_path or ''
    elseif field == 'header' then return (request.headers or {})[condition.key] or ''
    elseif field == 'method' then return upper(request.method)
    elseif field == 'ua' then return request.ua or ''
    elseif field == 'referer' then return request.referer or ''
    elseif field == 'country' then return upper(request.country)
    elseif field == 'asn' then return request.asn or ''
    elseif field == 'province' then return request.province or ''
    elseif field == 'city' then return request.city or ''
    elseif field == 'isp' then return request.isp or ''
    elseif field == 'http_version' then return request.http_version or ''
    elseif field == 'accept_language' then return request.accept_language or ''
    elseif field == 'tls_fingerprint' then return request.tls_fingerprint or ''
    end
    return ''
end

local function plain_find(subject, wanted) return subject:find(wanted, 1, true) ~= nil end

-- single tests one wanted value; regex(subject, pattern) is ngx.re.find in Nginx.
local function single(condition, got, wanted, regex)
    local op = condition.op
    if op == 'eq' or op == 'ne' then
        if condition.field == 'ip' then
            local a, b = parse_ip(got), parse_ip(wanted)
            return a ~= nil and a == b
        end
        return got == wanted
    elseif op == 'contains' or op == 'not_contains' then
        return plain_find(got, wanted)
    elseif op == 'prefix' then
        return got:sub(1, #wanted) == wanted
    elseif op == 'suffix' then
        return wanted == '' or got:sub(-#wanted) == wanted
    elseif op == 'regex' or op == 'not_regex' then
        return regex(got, wanted) and true or false
    elseif op == 'in_cidr' or op == 'not_in_cidr' then
        local address = parse_ip(got)
        local base, bits = cidr(wanted)
        return address ~= nil and base ~= nil and in_prefix(address, base, bits)
    end
    return false
end

local function default_regex(subject, pattern)
    return ngx.re.find(subject, pattern, 'jo') ~= nil
end

-- condition_holds tests one condition.
function M.condition_holds(condition, request, regex)
    local got = value(condition, request)
    local op = condition.op
    if op == 'exists' then return got ~= '' end
    if op == 'not_exists' then return got == '' end
    local matcher = regex or default_regex
    for _, wanted in ipairs(condition.values or {}) do
        if single(condition, got, wanted, matcher) then return not NEGATED[op] end
    end
    return NEGATED[op] == true
end

-- matches reports whether every condition holds ("且"); no conditions never match.
function M.matches(conditions, request, regex)
    if type(conditions) ~= 'table' or #conditions == 0 then return false end
    for _, condition in ipairs(conditions) do
        if not M.condition_holds(condition, request, regex) then return false end
    end
    return true
end

-- decide walks ordered ACL rules; the first match decides and a request that
-- matches none gets the default action. Returns the action and the 1-based rule
-- (0 for the default). / R-ACL-01
function M.decide(rules, default_action, request, regex)
    for index, rule in ipairs(rules or {}) do
        if M.matches(rule.conditions, request, regex) then return rule.action, index end
    end
    return default_action, 0
end

return M
