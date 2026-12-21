-- M7-04: local-only control of the firewall state for the Agent, on the same root-owned 0700
-- socket as the metering control. The Agent takes the queued bans to put them in the kernel
-- set, and lifts a ban early on an unblock task (M7-07).
local M = {}
local json = require('cjson.safe')
local firewall = require('cdn.cc.firewall')
local crawler = require('cdn.cc.crawler')

M.MAX_DRAIN = 500

-- list marks an empty result as a JSON array: cjson encodes an empty Lua table as `{}`, which the
-- Agent cannot read as a list (every idle poll failed with FIREWALL_CONTROL_RESPONSE_INVALID). With
-- the host test JSON library `empty_array_mt` is nil and setmetatable(t, nil) changes nothing.
local function list(items)
    if #items == 0 then setmetatable(items, json.empty_array_mt) end
    return items
end

function M.execute(input, dict)
    local req, err = json.decode(input)
    if not req or type(req) ~= 'table' then return { error = err or 'invalid request' } end
    for key in pairs(req) do
        if key ~= 'operation' and key ~= 'site' and key ~= 'ip' and key ~= 'limit'
            and key ~= 'engine' and key ~= 'verified' then
            return { error = 'unknown field' }
        end
    end
    dict = dict or ngx.shared.cdn_cc
    if req.operation == 'drain_bans' then
        local limit = tonumber(req.limit) or M.MAX_DRAIN
        if limit < 1 or limit > M.MAX_DRAIN then limit = M.MAX_DRAIN end
        return { bans = list(firewall.drain(dict, limit)) }
    end
    if req.operation == 'unban' then
        if type(req.site) ~= 'string' and type(req.site) ~= 'number' then return { error = 'site required' } end
        if type(req.ip) ~= 'string' or req.ip == '' then return { error = 'ip required' } end
        firewall.unban(dict, req.site, req.ip)
        return { unbanned = true }
    end
    if req.operation == 'drain_crawlers' then
        local limit = tonumber(req.limit) or M.MAX_DRAIN
        if limit < 1 or limit > M.MAX_DRAIN then limit = M.MAX_DRAIN end
        return { crawlers = list(crawler.drain(dict, limit)) }
    end
    if req.operation == 'crawler_result' then
        if type(req.verified) ~= 'boolean' or not crawler.record(dict, req.engine, req.ip, req.verified) then
            return { error = 'invalid result' }
        end
        return { recorded = true }
    end
    return { error = 'unknown operation' }
end

function M.http()
    if ngx.req.get_method() ~= 'POST' or ngx.var.uri ~= '/firewall' then return ngx.exit(404) end
    ngx.req.read_body()
    local body = ngx.req.get_body_data()
    if not body or #body > 1024 then return ngx.exit(400) end
    ngx.header.content_type = 'application/json'
    ngx.print(assert(json.encode(M.execute(body))))
end

return M
