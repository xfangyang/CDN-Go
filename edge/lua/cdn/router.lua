-- R-SITE-05/U-043: host + SNI + protocol/port identify one immutable-generation policy.
local policy = require('cdn.policy')
local M = {}
function M.reject()
    -- Keep the M3-04 module contract usable for callers that only supply the embedded page.
    if policy.pages then return require('cdn.error_page').respond('domain_not_configured') end
    ngx.status = 404
    ngx.header.content_type = 'text/html; charset=utf-8'
    ngx.header['X-CDN-Config-Version'] = policy.version
    ngx.header['X-CDN-Config-SHA256'] = policy.digest
    ngx.print(policy.page)
    return ngx.exit(404)
end
local function host()
    local raw = ngx.var.http_host
    if not raw or raw == '' then return nil end
    local presented = raw:lower():gsub(':%d+$', ''):gsub('%.$', '')
    if presented ~= ngx.var.host then return nil end
    if ngx.var.scheme == 'https' then
        local sni = ngx.var.ssl_server_name
        if not sni or sni == '' or sni:lower():gsub('%.$', '') ~= presented then return nil end
    end
    return presented
end
function M.matches(hosts) return hosts[host()] == true end
local function contains(values, wanted)
    for _, v in ipairs(values) do if v == wanted then return true end end
    return false
end
function M.resolve()
    local name = host()
    if not name then return nil end
    local exact, wildcard
    for _, site in ipairs(policy.value.sites) do
        if contains(site[ngx.var.scheme .. '_ports'] or {}, tonumber(ngx.var.server_port)) then
            for _, domain in ipairs(site.hosts) do
                if domain == name then exact = site end
                if domain:sub(1, 2) == '*.' then
                    local suffix = domain:sub(2)
                    local label = name:sub(1, #name - #suffix)
                    if name:sub(-#suffix) == suffix and label ~= '' and not label:find('.', 1, true) then
                        wildcard = site
                    end
                end
            end
        end
    end
    return exact or wildcard
end
-- R-SITE-12: the first disable reason picks the page; ARREARS, USER and
-- ADMIN_LOCK all show 站点锁定.
function M.disable_page(reasons)
    local reason = reasons and reasons[1]
    if not reason then return nil end
    return ({ PACKAGE_EXPIRED = 'package_expired', TRAFFIC_EXHAUSTED = 'traffic_exhausted' })[reason]
        or 'site_locked'
end
function M.access()
    local site = M.resolve()
    if not site then return M.reject() end
    ngx.ctx.cdn_resource = site
    require('cdn.metering').enter('site', site)
    local page = M.disable_page(site.disable_reasons)
    if not page and not require('cdn.package_limit').enter(site) then
        page = 'connection_limit'
    end
    require('cdn.logger').prepare(site)
    if page then return require('cdn.error_page').respond(page) end
    return require('cdn.proxy').access(site)
end
function M.stream()
    local port, protocol = tonumber(ngx.var.server_port), ngx.var.protocol
    for _, stream in ipairs(policy.value.streams) do
        for _, listen in ipairs(stream.listens) do
            if listen.port == port and listen.protocol == protocol then
                ngx.ctx.cdn_resource = stream
                require('cdn.logger').stream(stream)
                require('cdn.metering').enter('stream', stream)
                if stream.disabled then
                    ngx.ctx.cdn_billable, ngx.ctx.cdn_blocked = false, true
                    return ngx.exit(ngx.ERROR)
                end
                return
            end
        end
    end
    return ngx.exit(ngx.ERROR)
end
return M
