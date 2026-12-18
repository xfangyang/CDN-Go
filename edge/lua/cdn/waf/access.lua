-- M7-08 / §10.6 step 7: the access-phase glue of the WAF. It reads the request from Nginx, hands
-- it to the pure engine and answers a blocked request with 403 and the WAF page, which shows the
-- request ID. Runs after ACL and CC, in the order the specification fixes: allow rules, rule
-- libraries, then the built-in modules (only the last exists so far). / R-WAF-01, R-WAF-04
local engine = require('cdn.waf.engine')
local libinjection = require('cdn.waf.libinjection')
local policy = require('cdn.policy')
local json = require('cjson.safe')

local M = {}

-- The libinjection adapter and the JSON decoder; set by prepare in the master, before workers fork.
local deps = { json_decode = function(text) return json.decode(text) end }

-- LIBRARY is where the runtime package keeps the shared library.
M.LIBRARY = '/lib/libinjection.so.4'

-- prepare loads what the WAF needs, once, while the master can still read the runtime: libinjection
-- (only when some site switches SQL injection or XSS on) and a JSON decoder with the depth limit.
-- A node that cannot load the library refuses the configuration instead of running without the check.
function M.prepare(value, runtime_home)
    local needed = false
    for _, site in ipairs(value.sites) do
        if engine.needs_detector(site.waf) then needed = true end
    end
    if needed then
        assert(type(runtime_home) == 'string' and runtime_home ~= '', 'WAF_RUNTIME_UNKNOWN')
        local detector, err = libinjection.load(runtime_home .. M.LIBRARY)
        assert(detector, err or 'WAF_LIBINJECTION_UNAVAILABLE')
        deps.detector = detector
    end
    local limits = engine.limits(value.firewall and value.firewall.waf)
    local created, instance = pcall(json.new)
    if created and instance and instance.decode_max_depth then
        instance.decode_max_depth(limits.json_depth + 1)
        deps.json_decode = function(text) return instance.decode(text) end
    end
end

-- body reads the request body for the WAF: from memory, or from the temporary file Nginx wrote.
-- A body over `cap` is not read.
local function body(cap)
    ngx.req.read_body()
    local data = ngx.req.get_body_data()
    if data then
        if #data > cap then return nil, #data end
        return data
    end
    local path = ngx.req.get_body_file()
    if not path then return '' end
    local file = io.open(path, 'rb')
    -- A body that cannot be read cannot be judged: it counts as over the limit.
    if not file then return nil, cap + 1 end
    local size = file:seek('end')
    if size > cap then
        file:close()
        return nil, size
    end
    file:seek('set')
    local text = file:read(cap) or ''
    file:close()
    return text, size
end

local function request_of()
    local uri = ngx.var.request_uri or ''
    local path, query = uri:match('^([^?]*)%??(.*)$')
    return {
        path = path, query = query ~= '' and query or nil, headers = ngx.req.get_headers(200),
        method = ngx.req.get_method(), content_type = ngx.var.content_type,
        content_length = tonumber(ngx.var.content_length), body = body,
    }
end

-- run returns true when the request was answered here.
function M.run(site)
    local waf = site.waf
    if not waf or not waf.enabled then return false end
    local section = policy.value.firewall and policy.value.firewall.waf
    if section and not section.enabled then return false end
    local settings = engine.settings(waf)
    if #settings.active == 0 then return false end
    local result = engine.inspect(settings, engine.limits(section), request_of(), deps)
    if #result.events > 0 then ngx.ctx.cdn_waf = result.events end
    if result.action ~= 'block' then return false end
    ngx.ctx.cdn_blocked_by = 'WAF'
    require('cdn.error_page').respond('waf')
    return true
end

return M
