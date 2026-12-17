-- Test helper: MD5 in pure LuaJIT, standing in for ngx.md5 under busted.
local bit = require('bit')
local band, bor, bxor, bnot, lshift, rshift, rol = bit.band, bit.bor, bit.bxor, bit.bnot, bit.lshift, bit.rshift, bit.rol

local K, S = {}, {
    7, 12, 17, 22, 7, 12, 17, 22, 7, 12, 17, 22, 7, 12, 17, 22, 5, 9, 14, 20, 5, 9, 14, 20, 5, 9, 14, 20, 5, 9, 14, 20,
    4, 11, 16, 23, 4, 11, 16, 23, 4, 11, 16, 23, 4, 11, 16, 23, 6, 10, 15, 21, 6, 10, 15, 21, 6, 10, 15, 21, 6, 10, 15, 21,
}
for i = 0, 63 do K[i] = math.floor(math.abs(math.sin(i + 1)) * 4294967296) % 4294967296 end

local function le32(n) return string.char(band(n, 255), band(rshift(n, 8), 255), band(rshift(n, 16), 255), band(rshift(n, 24), 255)) end

return function(message)
    local length = #message
    message = message .. '\128' .. string.rep('\0', (55 - length) % 64) .. le32(length * 8) .. le32(math.floor(length / 536870912))
    local a0, b0, c0, d0 = 0x67452301, 0xefcdab89, 0x98badcfe, 0x10325476
    for chunk = 1, #message, 64 do
        local m = {}
        for i = 0, 15 do
            local b1, b2, b3, b4 = message:byte(chunk + i * 4, chunk + i * 4 + 3)
            m[i] = bor(b1, lshift(b2, 8), lshift(b3, 16), lshift(b4, 24))
        end
        local a, b, c, d = a0, b0, c0, d0
        for i = 0, 63 do
            local f, g
            if i < 16 then f, g = bor(band(b, c), band(bnot(b), d)), i
            elseif i < 32 then f, g = bor(band(d, b), band(bnot(d), c)), (5 * i + 1) % 16
            elseif i < 48 then f, g = bxor(b, c, d), (3 * i + 5) % 16
            else f, g = bxor(c, bor(b, bnot(d))), (7 * i) % 16 end
            f = f + a + K[i] + m[g]
            a, d, c = d, c, b
            b = b + rol(f, S[i + 1])
        end
        a0, b0, c0, d0 = a0 + a, b0 + b, c0 + c, d0 + d
    end
    local out = {}
    for _, word in ipairs({ a0, b0, c0, d0 }) do
        word = word % 4294967296
        for shift = 0, 24, 8 do out[#out + 1] = string.format('%02x', band(rshift(word, shift), 255)) end
    end
    return table.concat(out)
end
