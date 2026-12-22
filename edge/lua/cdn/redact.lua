-- U-043: shared sanitization before JSON escaping or body truncation.
local M = {}
local function secret(key)
    key = tostring(key):lower():gsub('[^%w]', '')
    for _, word in ipairs({ 'authorization', 'cookie', 'password', 'passwd', 'secret', 'token',
        'credential', 'signature', 'privatekey', 'apikey', 'activationcode' }) do
        if key:find(word, 1, true) then return true end
    end
    return key == 'key' or key == 'pwd' or key == 'codeverifier'
end
-- secret tells whether a field name says its value must not be kept.
M.secret = secret
function M.text(value)
    value = tostring(value or '')
    local lower = value:lower()
    if lower:find('bearer ', 1, true) or lower:find('basic ', 1, true)
        or value:find('-----BEGIN', 1, true) then return '[REDACTED]' end
    return value
end
function M.value(value, depth)
    depth = depth or 0
    if depth > 20 then return '[OMITTED]' end
    if type(value) ~= 'table' then return type(value) == 'string' and M.text(value) or value end
    local result = {}
    for key, v in pairs(value) do
        result[key] = secret(key) and '[REDACTED]' or M.value(v, depth + 1)
    end
    return result
end
-- hidden is the set of extra parameter names to redact (URL authentication signatures), as
-- a list; names are compared in lower case.
local function hidden_set(list)
    if type(list) ~= 'table' or #list == 0 then return nil end
    local set = {}
    for _, name in ipairs(list) do set[tostring(name):lower()] = true end
    return set
end
function M.query(value, extra)
    local hidden = hidden_set(extra)
    return (tostring(value or ''):gsub('([^&;=?]+)=([^&;#]*)', function(key, v)
        local decoded = ngx.unescape_uri(key):lower()
        if secret(decoded) or (hidden and hidden[decoded]) then return key .. '=[REDACTED]' end
        return key .. '=' .. M.text(v)
    end))
end
function M.url(value, extra)
    value = M.text(value):gsub('(https?://)[^/@]+@', '%1[REDACTED]@')
    local base, query = value:match('^(.-)%?(.*)$')
    if not base then return value end
    return base .. '?' .. M.query(query, extra)
end
function M.body(raw, content_type, limit)
    local value
    if content_type:find('application/json', 1, true) then value = require('cjson.safe').decode(raw)
    elseif content_type:find('application/x-www-form-urlencoded', 1, true) then
        value = ngx.decode_args(raw, 100)
    end
    if type(value) ~= 'table' then return nil end
    local encoded = require('cjson.safe').encode(M.value(value))
    if not encoded then return nil end
    -- Preserve complete UTF-8 characters before native nginx JSON escaping.
    local result = encoded:sub(1, limit)
    if #encoded > limit then
        local cut = #result
        while cut > 0 and result:byte(cut) >= 128 and result:byte(cut) < 192 do cut = cut - 1 end
        if cut > 0 and result:byte(cut) >= 192 then result = result:sub(1, cut - 1) end
    end
    return result
end
return M
