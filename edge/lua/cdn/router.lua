-- R-SITE-05 / U-042: default deny, including known SNI with another Host.
local policy = require('cdn.policy')
local M = {}
function M.reject()
    ngx.status = 404
    ngx.header.content_type = 'text/html; charset=utf-8'
    ngx.header['X-CDN-Config-Version'] = policy.version
    ngx.header['X-CDN-Config-SHA256'] = policy.digest
    ngx.print(policy.page)
    return ngx.exit(404)
end
function M.matches(hosts)
    local raw_host = ngx.var.http_host
    if not raw_host or raw_host == '' then return false end
    local host = ngx.var.host
    local presented = raw_host:lower():gsub(':%d+$', ''):gsub('%.$', '')
    if presented ~= host then return false end
    if not hosts[host] then return false end
    if ngx.var.scheme == 'https' then
        local sni = ngx.var.ssl_server_name
        if not sni or sni == '' or sni:lower():gsub('%.$', '') ~= host then return false end
    end
    return true
end
return M
