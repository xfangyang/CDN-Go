-- M3-05: sanitize in request/header phases; nginx owns append/rotation and final byte variables.
local policy = require('cdn.policy')
local redact = require('cdn.redact')
local json = require('cjson.safe')
local M = {}
local function set(name, value) ngx.var['cdn_' .. name] = tostring(value or '') end
local function identity(resource, kind)
    set('node_id', policy.value.node.id)
    set('config_version', policy.version)
    if ngx.config.subsystem == 'stream' then set('stream_id', resource.id)
    else set('site_id', kind == 'site' and resource.id or '') end
    set('user_id', resource and resource.user_id)
    set('user_package_id', resource and resource.user_package_id)
end
function M.prepare(site)
    identity(site, 'site')
    local options = site.log_options or {}
    local mask = 0
    if options.request_headers then
        set('req_headers_json', assert(json.encode(redact.value(ngx.req.get_headers()))))
        mask = mask + 1
    end
    if options.request_body then
        -- Do not read an unbounded/chunked body merely for logging. Proxying remains unchanged.
        local length = tonumber(ngx.var.content_length)
        if length and length >= 0 and length <= 65536 then
            ngx.req.read_body()
            local raw = ngx.req.get_body_data()
            if raw then
                local body = redact.body(raw, (ngx.var.content_type or ''):lower(),
                    (options.request_body_limit_kib or 4) * 1024)
                if body then set('req_body', body); mask = mask + 4 end
            end
        end
    end
    ngx.ctx.cdn_log_mask = mask
end
function M.headers()
    local ctx = ngx.ctx
    local resource = ctx.cdn_resource
    identity(resource or {}, resource and 'site' or '')
    local mask = ctx.cdn_log_mask or 0
    if resource and resource.log_options and resource.log_options.response_headers then
        set('resp_headers_json', assert(json.encode(redact.value(ngx.resp.get_headers()))))
        mask = mask + 2
    end
    set('log_mask', mask)
    -- URL authentication signatures are left out however the request ended: refused by a ban
    -- or a list, let through by a whitelist, redirected. The site's own settings say which
    -- parameters those are, so it does not depend on the CC rules having run. / §9.12
    local hidden = resource and resource.cc and require('cdn.cc.url_auth').names(resource.cc)
    set('uri', redact.url(ngx.var.request_uri, hidden))
    set('args', redact.query(ngx.var.args, hidden))
    set('referer', redact.url(ngx.var.http_referer, hidden))
    set('user_agent', redact.text(ngx.var.http_user_agent))
    set('blocked_by', ctx.cdn_blocked_by)
end
function M.stream(resource) identity(resource, 'stream') end
return M
