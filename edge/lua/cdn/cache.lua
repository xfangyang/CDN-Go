-- M4-06/U-065: one request decision drives native caching and CACHE_ONLY routing.
local M = {}

local function portable(value)
    local i = 1
    while i <= #value do
        local byte = value:byte(i)
        if byte < 32 or byte == 127 then return false end
        if byte < 128 then i = i + 1
        else
            local count = byte >= 194 and byte <= 223 and 2 or byte >= 224 and byte <= 239 and 3
                or byte >= 240 and byte <= 244 and 4
            if not count or i + count - 1 > #value then return false end
            local next_byte = value:byte(i + 1)
            if byte == 224 and next_byte < 160 or byte == 237 and next_byte > 159
                or byte == 240 and next_byte < 144 or byte == 244 and next_byte > 143 then return false end
            for offset = 1, count - 1 do
                local continuation = value:byte(i + offset)
                if continuation < 128 or continuation > 191 then return false end
            end
            i = i + count
        end
    end
    return true
end

local function scope(rule, request)
    local path = request.uri
    if rule.scope == 'ALL' then return true end
    if rule.scope == 'HOME' then return path == '/' end
    if rule.scope == 'PATH' then return path == rule.value end
    if rule.scope == 'DIRECTORY' then
        return path:sub(1, #rule.value) == rule.value
    end
    if rule.scope == 'SUFFIX' then return path:sub(-#rule.value) == rule.value end
    error('CACHE_SCOPE_INVALID')
end

local function subject(condition, request)
    if condition.field == 'REQUEST_URI' then return request.raw_uri end
    if condition.field == 'URI' then return request.uri end
    if condition.field == 'IP' then return request.ip end
    if condition.field == 'PROTOCOL' then return request.scheme end
    if condition.field == 'HOST' then return request.host end
    if condition.field == 'ARG' then
        local value = request.args[condition.name]
        if type(value) == 'table' then return value end
        if value == true then return '' end
        return value
    end
    if condition.field == 'VARIABLE' then return request.variables[condition.name] or '' end
    error('CACHE_BYPASS_INVALID')
end

local function matches(condition, request, regex)
    local value = subject(condition, request)
    local function match(text)
        if not portable(text) then return false end
        local found, err = regex(text, condition.pattern)
        assert(not err, 'CACHE_PATTERN_INVALID')
        return found ~= nil and found ~= false
    end
    if value == nil then return false end
    if type(value) == 'table' then
        for _, item in ipairs(value) do if match(item == true and '' or item) then return true end end
        return false
    end
    return match(value)
end

function M.decide(cache, request, regex)
    if request.method ~= 'GET' and request.method ~= 'HEAD' then return nil end
    for index, rule in ipairs(cache.rules) do
        if scope(rule, request) then
            for _, condition in ipairs(rule.bypass) do
                if matches(condition, request, regex) then return nil end
            end
            return { index = index, rule = rule }
        end
    end
end

local function framed(value) return #value .. ':' .. value end
function M.key(site_id, decision, request)
    local uri = request.raw_uri
    if decision.rule.ignore_query then uri = uri:match('^[^?]*') end
    local values = { site_id, tostring(decision.index), request.scheme,
        request.host, tostring(request.port), uri }
    local out = {}
    for _, value in ipairs(values) do out[#out + 1] = framed(value) end
    return table.concat(out)
end

function M.request()
    local variables = {}
    for _, name in ipairs({ 'request_method', 'request_uri', 'uri', 'host', 'scheme', 'remote_addr',
        'http_user_agent', 'http_referer', 'http_cookie', 'http_authorization' }) do
        variables[name] = ngx.var[name] or ''
    end
    return { method = ngx.req.get_method(), raw_uri = ngx.var.request_uri, uri = ngx.var.uri,
        host = ngx.var.host, scheme = ngx.var.scheme, port = tonumber(ngx.var.server_port),
        ip = ngx.var.remote_addr, args = ngx.req.get_uri_args(0), variables = variables }
end

function M.current(cache, request)
    return M.decide(cache, request or M.request(), function(value, pattern)
        local from, _, err = ngx.re.find(value, pattern, 'jou')
        return from, err
    end)
end
return M
