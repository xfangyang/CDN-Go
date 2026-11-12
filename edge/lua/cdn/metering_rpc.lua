-- M3-06: local-only control, protected by the root-owned 0700 socket directory.
local M = {}
local json = require('cjson.safe')
local metering = require('cdn.metering')
function M.execute(input)
    local req, err = json.decode(input)
    if not req or type(req) ~= 'table' then return { error = err or 'invalid request' } end
    for key in pairs(req) do
        if key ~= 'operation' and key ~= 'minute' and key ~= 'revision' then
            return { error = 'unknown field' }
        end
    end
    local counter = metering.instance()
    if req.operation == 'package_activity' then
        return { package_activity = metering.package_activity() }
    end
    if req.operation == 'minutes' then return { minutes = counter:minutes() } end
    if req.operation == 'snapshot' then
        local ok
        ok, err = counter:seal(req.minute)
        if not ok then return { error = err } end
        local rows, revision
        rows, err, revision = counter:snapshot(req.minute)
        if not rows then return { error = err } end
        return { rows = rows, revision = revision }
    end
    if req.operation == 'release' then
        local ok
        ok, err = counter:release(req.minute, req.revision)
        return ok and { released = true } or { error = err }
    end
    if req.operation == 'expiry_summary' then
        local summary, revision
        summary, err, revision = counter:expiry_summary(req.minute)
        if not summary then return { error = err } end
        return { summary = summary, revision = revision }
    end
    return { error = 'unknown operation' }
end
function M.http()
    if ngx.req.get_method() ~= 'POST' or ngx.var.uri ~= '/metering' then return ngx.exit(404) end
    ngx.req.read_body()
    local body = ngx.req.get_body_data()
    if not body or #body > 1024 then return ngx.exit(400) end
    ngx.header.content_type = 'application/json'
    ngx.print(assert(json.encode(M.execute(body))))
end
function M.stream()
    local sock, err = ngx.req.socket()
    if not sock then ngx.log(ngx.ERR, 'CDN_METERING_CONTROL_SOCKET: ', err); return end
    sock:settimeout(5000)
    local line
    line, err = sock:receive('*l')
    if not line or #line > 1024 then
        ngx.log(ngx.ERR, 'CDN_METERING_CONTROL_REQUEST: ', err or 'too large')
        return
    end
    local sent
    sent, err = sock:send(assert(json.encode(M.execute(line))) .. '\n')
    if not sent then ngx.log(ngx.ERR, 'CDN_METERING_CONTROL_RESPONSE: ', err) end
end
return M
