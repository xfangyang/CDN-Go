-- M8: a fingerprint of the client software as seen in one HTTP request, for the HTTP 指纹 ranking.
-- It is our own definition, so its values cannot be compared with other products. It covers the protocol
-- version, the names of the headers a client software always sends (in the order sent for HTTP/1.x,
-- sorted for HTTP/2 and 3, where the order is not available) and the values of Accept-Encoding and
-- Accept-Language. Headers that come and go from one request to the next are left out, and no cookie,
-- credential or address is read.
local M = {}

local VARIES = {
    cookie = true, referer = true, authorization = true, origin = true, range = true, priority = true,
    pragma = true, ['cache-control'] = true, ['content-length'] = true, ['content-type'] = true,
    ['if-match'] = true, ['if-none-match'] = true, ['if-range'] = true, ['if-modified-since'] = true,
    ['if-unmodified-since'] = true, ['upgrade-insecure-requests'] = true, ['x-forwarded-for'] = true,
    ['x-real-ip'] = true, ['x-requested-with'] = true,
}

local function stable(name)
    return not VARIES[name] and name:sub(1, 10) ~= 'sec-fetch-' and name:sub(1, 6) ~= 'x-cdn-'
end

local function first(value)
    if type(value) == 'table' then value = value[1] end
    return value or ''
end

-- encode builds the text that is hashed; names are in the order to be kept.
function M.encode(version, names, headers)
    local kept = {}
    for _, name in ipairs(names) do
        name = name:lower()
        if stable(name) then kept[#kept + 1] = name end
    end
    return table.concat({ string.format('%.1f', version), table.concat(kept, ','),
        first(headers['accept-encoding']), first(headers['accept-language']) }, '|')
end

-- names_of reads the header names of a raw HTTP/1.x request head, in the order sent.
function M.names_of(raw)
    local names, head = {}, true
    for line in raw:gmatch('[^\r\n]+') do
        if head then
            head = false
        else
            local name = line:match('^([^:%s]+)%s*:')
            if name then names[#names + 1] = name end
        end
    end
    return names
end

function M.current()
    local version = ngx.req.http_version()
    if not version then return '' end
    local headers = ngx.req.get_headers(100)
    local names
    if version < 2 then
        names = M.names_of(ngx.req.raw_header() or '')
    else
        names = {}
        for name in pairs(headers) do
            if name:sub(1, 1) ~= ':' then names[#names + 1] = name end
        end
        table.sort(names)
    end
    return ngx.md5(M.encode(version, names, headers))
end

return M
