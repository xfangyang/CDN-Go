-- M7-02: HMAC-SHA256, constant-time compare and URL-safe base64 for CC cookies and
-- challenge tokens (R-CC-03). The hash comes from lua-resty-string in OpenResty; busted
-- sets M.sha256 to a pure Lua implementation, so a missing library is never silently
-- replaced in production.
local M = {}

local bit = require('bit')

-- Loaded here, at preload time: workers cannot read the runtime tree later. Under busted
-- the library is absent and the spec installs its own M.sha256.
local sha_loaded, resty_sha256 = pcall(require, 'resty.sha256')
if not sha_loaded then resty_sha256 = nil end

-- sha256(binary) -> 32 raw bytes.
function M.sha256(data)
    local sha = resty_sha256:new()
    sha:update(data)
    return sha:final()
end

local BLOCK = 64

function M.hmac_sha256(key, message)
    if #key > BLOCK then key = M.sha256(key) end
    key = key .. string.rep('\0', BLOCK - #key)
    local inner, outer = {}, {}
    for i = 1, BLOCK do
        local k = key:byte(i)
        inner[i] = string.char(bit.bxor(k, 0x36))
        outer[i] = string.char(bit.bxor(k, 0x5c))
    end
    return M.sha256(table.concat(outer) .. M.sha256(table.concat(inner) .. message))
end

function M.hex(raw)
    return (raw:gsub('.', function(c) return string.format('%02x', c:byte()) end))
end

-- equal compares two strings without stopping at the first difference.
function M.equal(a, b)
    if type(a) ~= 'string' or type(b) ~= 'string' or #a ~= #b then return false end
    local diff = 0
    for i = 1, #a do diff = bit.bor(diff, bit.bxor(a:byte(i), b:byte(i))) end
    return diff == 0
end

local ALPHABET = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_'

-- b64url encodes without padding.
function M.b64url(data)
    local out = {}
    for i = 1, #data, 3 do
        local a, b, c = data:byte(i, i + 2)
        local n = a * 65536 + (b or 0) * 256 + (c or 0)
        local chars = { math.floor(n / 262144) % 64, math.floor(n / 4096) % 64, math.floor(n / 64) % 64, n % 64 }
        local keep = (b == nil) and 2 or (c == nil) and 3 or 4
        for j = 1, keep do out[#out + 1] = ALPHABET:sub(chars[j] + 1, chars[j] + 1) end
    end
    return table.concat(out)
end

local DECODE = {}
for i = 1, #ALPHABET do DECODE[ALPHABET:byte(i)] = i - 1 end

-- unb64url returns nil for anything that is not canonical unpadded URL-safe base64.
function M.unb64url(text)
    if type(text) ~= 'string' or #text % 4 == 1 then return nil end
    local out = {}
    for i = 1, #text, 4 do
        local n, count = 0, 0
        for j = i, math.min(i + 3, #text) do
            local v = DECODE[text:byte(j)]
            if v == nil then return nil end
            n, count = n * 64 + v, count + 1
        end
        n = n * 64 ^ (4 - count)
        local bytes = { math.floor(n / 65536) % 256, math.floor(n / 256) % 256, n % 256 }
        for j = 1, count - 1 do out[#out + 1] = string.char(bytes[j]) end
    end
    local decoded = table.concat(out)
    if M.b64url(decoded) ~= text then return nil end
    return decoded
end

return M
