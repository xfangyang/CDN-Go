-- M6-03 R2 / §9.9 高级设置: URL redirects, hotlink protection, header rewriting,
-- WebSocket and site error pages. Pure functions take their inputs so busted can
-- run them without Nginx; the Go signer has already validated every value.
local M = {}

local function host_matches(pattern, host)
    if pattern:sub(1, 2) == '*.' then
        local suffix = pattern:sub(2)
        return #host > #suffix and host:sub(-#suffix) == suffix
    end
    return pattern == host
end
M.host_matches = host_matches

-- redirect returns the target URL and status of the first matching rule.
-- find(subject, pattern) is ngx.re.find in Nginx.
function M.redirect(rules, request, find)
    for _, rule in ipairs(rules or {}) do
        local host_ok = rule.host == '' or rule.host == request.host
            or rule.host == request.host .. ':' .. tostring(request.port)
        if host_ok and (rule.pattern == '' or find(request.path, rule.pattern)) then
            local target = rule.target
            if rule.keep_path then target = target:gsub('/+$', '') .. request.request_uri end
            return target, rule.code
        end
    end
    return nil
end

-- referer_host extracts the lowercase host of an http(s) Referer.
function M.referer_host(referer)
    if type(referer) ~= 'string' or referer == '' then return nil end
    local host = referer:match('^[hH][tT][tT][pP][sS]?://([^/?#]+)')
    if not host then return false end
    host = host:gsub('^.*@', ''):gsub(':%d*$', ''):lower()
    return host
end

-- hotlink_allowed applies the Referer policy. ALLOW also admits the site's own hosts.
function M.hotlink_allowed(policy, site_hosts, referer)
    if not policy then return true end
    local host = M.referer_host(referer)
    if host == nil then return policy.allow_empty end
    if host == false then return policy.mode == 'DENY' end
    local listed = false
    for _, d in ipairs(policy.domains) do listed = listed or host_matches(d, host) end
    if policy.mode == 'DENY' then return not listed end
    for _, d in ipairs(site_hosts) do listed = listed or host_matches(d, host) end
    return listed
end

-- expand substitutes the request header variables; anything else stays literal.
function M.expand(value, vars)
    return (value:gsub('%$([a-z_]+)', function(name)
        local v = vars[name]
        if v == nil then return '$' .. name end
        return v
    end))
end

function M.websocket(advanced, upgrade)
    return advanced ~= nil and advanced.websocket == true and type(upgrade) == 'string'
        and upgrade:lower() == 'websocket'
end

function M.error_page(advanced, status)
    if not advanced then return nil end
    local code = status == 404 and '404' or (status >= 500 and status <= 504 and '50x') or nil
    for _, page in ipairs(advanced.error_pages) do
        if page.code == code then return page.html end
    end
    return nil
end

-- cors_origin returns the Access-Control-Allow-Origin value for a request
-- Origin, or nil when the policy does not admit it. / M6-03 A3
function M.cors_origin(policy, origin)
    if not policy or type(origin) ~= 'string' or origin == '' then return nil end
    for _, o in ipairs(policy.origins) do
        if o == '*' then return '*' end
        if o == origin:lower() then return origin end
    end
    return nil
end

-- cors_headers lists the headers for an admitted origin; preflight adds the
-- allowed methods, headers and max age.
function M.cors_headers(policy, origin, preflight)
    local allowed = M.cors_origin(policy, origin)
    if not allowed then return nil end
    local out = { ['Access-Control-Allow-Origin'] = allowed }
    if allowed ~= '*' then out['Vary'] = 'Origin' end
    if policy.credentials then out['Access-Control-Allow-Credentials'] = 'true' end
    if preflight then
        out['Access-Control-Allow-Methods'] = table.concat(policy.methods, ', ')
        if #policy.headers > 0 then out['Access-Control-Allow-Headers'] = table.concat(policy.headers, ', ') end
        if policy.max_age > 0 then out['Access-Control-Max-Age'] = tostring(policy.max_age) end
    end
    return out
end

-- access runs on the client-facing node before routing to the origin.
-- Returns true when the request was answered here.
function M.access(site, request)
    local a = site.advanced
    if not a then return false end
    local target, code = M.redirect(a.redirects, { host = ngx.var.host, port = tonumber(ngx.var.server_port),
        path = ngx.var.uri, request_uri = ngx.var.request_uri }, function(subject, pattern)
        return ngx.re.find(subject, pattern, 'jo') ~= nil
    end)
    if target then
        ngx.ctx.cdn_billable = false
        ngx.redirect(target, code)
        return true
    end
    if not M.hotlink_allowed(a.hotlink, site.hosts, ngx.var.http_referer) then
        require('cdn.error_page').respond('403')
        return true
    end
    -- A CORS preflight is answered here and never reaches the origin.
    if a.cors and ngx.req.get_method() == 'OPTIONS' and ngx.var.http_access_control_request_method then
        local headers = M.cors_headers(a.cors, ngx.var.http_origin, true)
        if headers then
            ngx.ctx.cdn_billable = false
            for name, value in pairs(headers) do ngx.header[name] = value end
            return ngx.exit(204) or true
        end
    end
    local vars = { client_ip = request.ip, host = ngx.var.host, scheme = ngx.var.scheme,
        request_uri = ngx.var.request_uri }
    for _, h in ipairs(a.request_headers) do ngx.req.set_header(h.name, M.expand(h.value, vars)) end
    return false
end

function M.headers(site)
    local a = site and site.advanced
    if not a then return end
    for _, h in ipairs(a.response_headers) do ngx.header[h.name] = h.value end
    local cors = a.cors and M.cors_headers(a.cors, ngx.var.http_origin, false)
    for name, value in pairs(cors or {}) do ngx.header[name] = value end
end

-- page answers the error_page named locations rendered for the site.
function M.page(status)
    local site = require('cdn.router').resolve()
    local html = site and M.error_page(site.advanced, status)
    if not html then return ngx.exit(status) end
    ngx.status = status
    ngx.header.content_type = 'text/html; charset=utf-8'
    ngx.print(html)
    return ngx.exit(status)
end
return M
