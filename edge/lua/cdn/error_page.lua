-- U-043 / R-SITE-05: HTML is data; substitutions never become Lua or nginx directives.
local M = {}
M.names = { 'ban', '400', '403', 'waf', '502', '504', 'traffic_exhausted',
    'package_expired', 'site_locked', 'domain_not_configured', 'node_ip', 'connection_limit' }
function M.escape(value)
    return tostring(value or ''):gsub('&', '&amp;'):gsub('<', '&lt;'):gsub('>', '&gt;')
        :gsub('"', '&quot;'):gsub("'", '&#39;')
end
function M.load(directory, overrides)
    local pages, allowed = {}, {}
    for _, name in ipairs(M.names) do
        allowed[name] = true
        local html = overrides[name]
        assert(html == nil or (type(html) == 'string' and #html <= 262144), 'PAGE_INVALID')
        if html == nil or html == '' then
            local file = assert(io.open(directory .. '/' .. name:gsub('_', '-') .. '.html', 'rb'))
            html = assert(file:read('*a'))
            assert(file:close())
        end
        pages[name] = html
    end
    for name in pairs(overrides) do assert(allowed[name], 'PAGE_UNKNOWN') end
    return pages
end
function M.render(pages, name, request_id)
    assert(pages[name], 'PAGE_UNKNOWN')
    local escaped = M.escape(request_id)
    return (pages[name]:gsub('{{request_id}}', function() return escaped end))
end
function M.respond(name)
    local policy = require('cdn.policy')
    local code = ({ ['400'] = 400, ['502'] = 502, ['504'] = 504,
        domain_not_configured = 404, node_ip = 404, connection_limit = 503 })[name] or 403
    ngx.ctx.cdn_billable = false
    ngx.ctx.cdn_blocked = true
    ngx.status = code
    ngx.header.content_type = 'text/html; charset=utf-8'
    ngx.header['X-CDN-Config-Version'] = policy.version
    ngx.header['X-CDN-Config-SHA256'] = policy.digest
    ngx.print(M.render(policy.pages, name, ngx.var.request_id))
    return ngx.exit(code)
end
return M
