-- M7-08: what the detection modules share: the kinds of value they look at, a pure-Lua base64
-- decoder (the runtime may be unreadable by workers, so nothing is fetched lazily) and small
-- text helpers. Modules use plain strings and Lua patterns only, so they behave the same under
-- busted and in the worker.
local bit = require('bit')
local M = {}

-- Every inspected value has a kind; a module lists the kinds it wants.
--   path        the request path             arg, arg_name       query string name and value
--   cookie      a cookie value               form, form_name     form field (urlencoded or multipart)
--   header      a request header value       json_value, json_key  members of a JSON body
--   body        a body that is none of the above (text)   xml_body  an XML or SOAP body (markup is its nature,
--               so the XSS module leaves it alone)   binary_head  the first bytes of a binary body
--   filename    the name of an uploaded file file_head           the first bytes of an uploaded file
function M.kinds(...)
    local set = {}
    for _, list in ipairs({ ... }) do
        for _, kind in ipairs(list) do set[kind] = true end
    end
    return set
end

M.VALUES = { 'arg', 'form', 'json_value', 'cookie' }
M.NAMES = { 'arg_name', 'form_name', 'json_key' }
M.WIDE = { 'arg', 'form', 'json_value', 'cookie', 'header', 'body', 'xml_body', 'path' }

local find, sub, byte, char = string.find, string.sub, string.byte, string.char

-- first returns the first of the plain strings the text contains, with its position.
function M.first(text, list)
    local best, at
    for _, needle in ipairs(list) do
        local position = find(text, needle, 1, true)
        if position and (not at or position < at) then best, at = needle, position end
    end
    return best, at
end

-- around returns the text near a position, for the log.
function M.around(text, position, length)
    return sub(text, math.max(1, position - 16), position + (length or 64))
end

local B64 = {}
do
    local alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/'
    for i = 1, #alphabet do B64[byte(alphabet, i)] = i - 1 end
    B64[byte('-')], B64[byte('_')] = 62, 63
end

-- base64 decodes at most `limit` bytes of output, from the standard or the URL-safe alphabet.
-- It stops at the first byte outside the alphabet (padding or the end of the token).
function M.base64(text, limit)
    local out, n, acc, bits = {}, 0, 0, 0
    for i = 1, #text do
        local value = B64[byte(text, i)]
        if not value then break end
        acc = (acc * 64 + value) % 16777216
        bits = bits + 6
        if bits >= 8 then
            bits = bits - 8
            n = n + 1
            out[n] = char(bit.band(bit.rshift(acc, bits), 255))
            if n >= limit then break end
        end
    end
    return table.concat(out)
end

return M
