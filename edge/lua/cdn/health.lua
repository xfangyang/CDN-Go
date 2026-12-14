-- M6-03 A3 / §9.9 健康检查: probe each origin upstream a site actually uses and
-- let lua-resty-upstream-healthcheck mark failing servers down.
local M = {}
-- Loaded with the other modules in init (see cdn.init); unit tests have no ngx.
local loaded, checker = pcall(require, 'resty.upstream.healthcheck')

local function add(out, seen, port, tls)
    if not seen[port] then
        seen[port] = true
        out[#out + 1] = { port = port, tls = tls }
    end
end

-- Mirrors the agent's upstream names (cdn_origin_<site>_<port>) and the
-- proxy's scheme choice, so unused upstreams are not probed.
function M.targets(site)
    local origin, out, seen = site.origin, {}, {}
    local check = origin.health_check
    if type(check) ~= 'table' then return out end
    if origin.protocol == 'HTTP' or origin.protocol == 'FOLLOW_SCHEME' then add(out, seen, origin.http_port, false) end
    if origin.protocol == 'HTTPS' or origin.protocol == 'FOLLOW_SCHEME' then add(out, seen, origin.https_port, true) end
    if origin.protocol == 'FOLLOW_SCHEME_PORT' then
        for _, port in ipairs(site.http_ports or {}) do add(out, seen, port, false) end
        for _, port in ipairs(site.https_ports or {}) do add(out, seen, port, true) end
    end
    local host = check.host
    if host == '' then
        host = origin.host_mode == 'FIXED' and origin.fixed_host or (site.hosts[1] or ''):gsub('^%*%.', 'www.')
    end
    local request = 'GET ' .. check.path .. ' HTTP/1.0\r\nHost: ' .. host
        .. '\r\nUser-Agent: cdn-go-health\r\nConnection: close\r\n\r\n'
    for _, target in ipairs(out) do
        target.upstream = 'cdn_origin_' .. site.id .. '_' .. target.port
        target.request, target.sni, target.statuses = request, host:gsub(':%d+$', ''), check.statuses
    end
    return out
end

function M.start(value)
    if ngx.config.subsystem ~= 'http' or type(value) ~= 'table' or type(value.sites) ~= 'table' then return end
    for _, site in ipairs(value.sites) do
        for _, target in ipairs(type(site.origin) == 'table' and M.targets(site) or {}) do
            if not loaded then
                ngx.log(ngx.ERR, 'origin health check unavailable: ', checker)
                return
            end
            local ok, err = checker.spawn_checker({
                shm = 'cdn_health', upstream = target.upstream, type = target.tls and 'https' or 'http',
                http_req = target.request, host = target.sni, ssl_verify = false, valid_statuses = target.statuses,
                interval = 5000, timeout = 3000, fall = 3, rise = 2, concurrency = 4,
            })
            if not ok then ngx.log(ngx.ERR, 'origin health check ', target.upstream, ': ', err) end
        end
    end
end

return M
