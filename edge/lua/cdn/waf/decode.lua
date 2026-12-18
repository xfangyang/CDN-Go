-- M7-08 / §10.8: the decoding pipeline of the WAF. Attackers hide a payload behind layers of
-- encoding, so every module looks at the value after the steps it asked for. Steps always run in
-- the fixed order below, whatever order a module lists them in, and a step is never applied
-- twice, except that URL decoding runs for up to two layers. All functions are pure.
local M = {}

local char, find, gsub, lower = string.char, string.find, string.gsub, string.lower

-- Canonical order. A module names the steps it needs. `nul` comes after the decoders because they
-- can produce NUL bytes (`%00`), and the blanks are made one only after every comment is gone.
M.ORDER = { 'url', 'html', 'escapes', 'nul', 'sql_comments', 'whitespace', 'lower' }
local KNOWN = {}
for _, name in ipairs(M.ORDER) do KNOWN[name] = true end

-- utf8 encodes one code point; nil for values no decoder may produce (surrogates, out of range, NUL).
local function utf8(cp)
    if cp == nil or cp <= 0 or cp > 0x10FFFF or (cp >= 0xD800 and cp <= 0xDFFF) then return nil end
    if cp < 0x80 then return char(cp) end
    if cp < 0x800 then return char(0xC0 + math.floor(cp / 64), 0x80 + cp % 64) end
    if cp < 0x10000 then
        return char(0xE0 + math.floor(cp / 4096), 0x80 + math.floor(cp / 64) % 64, 0x80 + cp % 64)
    end
    return char(0xF0 + math.floor(cp / 262144), 0x80 + math.floor(cp / 4096) % 64,
        0x80 + math.floor(cp / 64) % 64, 0x80 + cp % 64)
end
M.utf8 = utf8

-- nul removes NUL bytes (`%00` truncates names and paths in some servers).
function M.nul(value)
    if not find(value, '%z') then return value end
    return (gsub(value, '%z', ''))
end

-- url_once decodes `%XX`, the IIS form `%uXXXX` and `+`. Anything malformed stays as written.
local function url_once(value)
    if not find(value, '[%%+]') then return value, false end
    local changed = false
    local out = gsub(value, '%%[uU](%x%x%x%x)', function(hex)
        local text = utf8(tonumber(hex, 16))
        if text then changed = true end
        return text
    end)
    out = gsub(out, '%%(%x%x)', function(hex)
        changed = true
        return char(tonumber(hex, 16))
    end)
    if find(out, '+', 1, true) then
        out = gsub(out, '%+', ' ')
        changed = true
    end
    return out, changed
end

-- url decodes up to two layers: `%2527` is the usual way past a filter that decodes once.
function M.url(value)
    local out, changed = url_once(value)
    if changed and find(out, '%%') then out = url_once(out) end
    return out
end

-- The entities that matter for markup and quoting; a browser reads these without a semicolon too.
local NAMED = {
    lt = '<', gt = '>', amp = '&', quot = '"', apos = "'", nbsp = ' ', tab = '\t', newline = '\n',
    Tab = '\t', NewLine = '\n',
    colon = ':', semi = ';', lpar = '(', rpar = ')', sol = '/', bsol = '\\', equals = '=', comma = ',',
    period = '.', lsqb = '[', rsqb = ']', lcub = '{', rcub = '}', num = '#', percnt = '%', plus = '+',
    excl = '!', quest = '?', commat = '@', dollar = '$', ast = '*', grave = '`', vert = '|', lowbar = '_',
}

function M.html(value)
    if not find(value, '&', 1, true) then return value end
    -- Leading zeros are allowed to any length by browsers: `&#0000106;` is `j`.
    local out = gsub(value, '&#[xX](%x+);?', function(hex)
        hex = gsub(hex, '^0+', '')
        if #hex > 6 then return nil end
        return utf8(tonumber(hex, 16))
    end)
    out = gsub(out, '&#(%d+);?', function(digits)
        digits = gsub(digits, '^0+', '')
        if #digits > 7 then return nil end
        return utf8(tonumber(digits))
    end)
    out = gsub(out, '&(%a+);', function(name) return NAMED[name] end)
    -- Browsers decode these four without the closing semicolon.
    out = gsub(out, '&([lLgGaAqQ][tTmMuU][pPoO]?[tT]?)', function(name)
        return ({ lt = '<', gt = '>', amp = '&', quot = '"' })[lower(name)]
    end)
    return out
end

-- escapes decodes the escapes of programming languages: `\uXXXX` (with surrogate pairs),
-- `\u{...}`, `\xXX`.
function M.escapes(value)
    if not find(value, '\\', 1, true) then return value end
    local out = gsub(value, '\\[uU]([dD][89abAB]%x%x)\\[uU]([dD][c-fC-F]%x%x)', function(high, low)
        local cp = 0x10000 + (tonumber(high, 16) - 0xD800) * 1024 + (tonumber(low, 16) - 0xDC00)
        return utf8(cp)
    end)
    out = gsub(out, '\\[uU]{(%x+)}', function(hex)
        hex = gsub(hex, '^0+', '')
        if #hex > 6 then return nil end
        return utf8(tonumber(hex, 16))
    end)
    out = gsub(out, '\\[uU](%x%x%x%x)', function(hex) return utf8(tonumber(hex, 16)) end)
    out = gsub(out, '\\[xX](%x%x)', function(hex)
        local n = tonumber(hex, 16)
        return n > 0 and char(n) or nil
    end)
    return out
end

-- sql_comments turns comments into a blank, the way a database reads them: `UNION/**/SELECT` is two
-- words. The body of a MySQL `/*!50000 ... */` comment is code, so it is kept.
function M.sql_comments(value)
    if not (find(value, '/*', 1, true) or find(value, '--', 1, true)) then return value end
    local out = gsub(value, '/%*!%d*', ' ')
    out = gsub(out, '/%*.-%*/', ' ')
    out = gsub(out, '/%*.*$', ' ')
    out = gsub(out, '%*/', ' ')
    out = gsub(out, '%-%-[ \t][^\r\n]*', ' ')
    return out
end

-- whitespace makes every kind of blank, control character and no-break space one space.
function M.whitespace(value)
    local out = gsub(value, '[%s%c]+', ' ')
    if find(out, '\194\160', 1, true) or find(out, '\227\128\128', 1, true) or find(out, '\226\128', 1, true) then
        out = gsub(out, '\194\160', ' ')
        out = gsub(out, '\227\128\128', ' ')
        out = gsub(out, '\226\128[\128-\138]', ' ')
        out = gsub(out, '\226\128[\139-\141]', '')
        out = gsub(out, ' +', ' ')
    end
    return out
end

function M.to_lower(value) return lower(value) end

local STEP = {
    nul = M.nul, url = M.url, html = M.html, escapes = M.escapes,
    sql_comments = M.sql_comments, whitespace = M.whitespace, lower = M.to_lower,
}

-- normalize returns the list of steps in canonical order and a key that names the set.
function M.normalize(steps)
    local wanted = {}
    for _, name in ipairs(steps or {}) do
        assert(KNOWN[name], 'WAF_DECODE_STEP_UNKNOWN')
        wanted[name] = true
    end
    local list = {}
    for _, name in ipairs(M.ORDER) do
        if wanted[name] then list[#list + 1] = name end
    end
    return list, table.concat(list, ',')
end

-- Decoder holds one inspected value and the results of the steps already run on it, so that
-- modules asking for the same steps (or a prefix of them) share the work.
local Decoder = {}
Decoder.__index = Decoder

function M.new(value)
    return setmetatable({ raw = value, memo = { [''] = value } }, Decoder)
end

-- view returns the value after the given normalized step list.
function Decoder:view(list)
    local key, current = '', self.raw
    for _, name in ipairs(list) do
        key = key == '' and name or (key .. ',' .. name)
        local cached = self.memo[key]
        if cached == nil then
            cached = STEP[name](current)
            self.memo[key] = cached
        end
        current = cached
    end
    return current
end

return M
