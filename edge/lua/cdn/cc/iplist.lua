-- M7-04: a list of IP addresses and CIDR ranges (the global white and black lists), compiled
-- once per policy so a lookup costs one table probe per distinct prefix length, however
-- long the list is. IPv4-mapped IPv6 addresses count as IPv4, like the rest of the CC code.
local bit = require('bit')
local matcher = require('cdn.cc.matcher')
local M = {}

-- masked keeps the first `bits` bits of an address and clears the rest.
local function masked(addr, bits)
    local whole = math.floor(bits / 8)
    local rest = bits % 8
    local head = addr:sub(1, whole)
    if rest == 0 then return head end
    local keep = bit.band(bit.lshift(0xff, 8 - rest), 0xff)
    return head .. string.char(bit.band(addr:byte(whole + 1), keep))
end

-- compile reads textual entries; an entry that does not parse is a policy error, because the
-- master has validated every list before it sent it.
function M.compile(entries)
    local sets, order = {}, {}
    for _, text in ipairs(entries or {}) do
        local base, bits = matcher.cidr(text)
        assert(base, 'FIREWALL_LIST_ENTRY_INVALID')
        local key = #base .. ':' .. bits
        if not sets[key] then
            sets[key] = { length = #base, bits = bits, members = {} }
            order[#order + 1] = sets[key]
        end
        sets[key].members[masked(base, bits)] = true
    end
    return { sets = order, count = #(entries or {}) }
end

-- has reports whether the textual address is covered by the list.
function M.has(list, ip)
    if not list or #list.sets == 0 then return false end
    local addr = matcher.parse_ip(ip)
    if not addr then return false end
    for _, set in ipairs(list.sets) do
        if set.length == #addr and set.members[masked(addr, set.bits)] then return true end
    end
    return false
end

return M
