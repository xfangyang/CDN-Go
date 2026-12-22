-- M7-08 / §10.6 step 7: the access-phase glue of the WAF. It reads the request from Nginx, hands
-- it to the pure engine and answers a blocked request with 403 and the WAF page, which shows the
-- request ID. Runs after ACL and CC, in the order the specification fixes: allow rules, rule
-- libraries, then the built-in modules (only the last exists so far). / R-WAF-01, R-WAF-04
local engine = require('cdn.waf.engine')
local libinjection = require('cdn.waf.libinjection')
local rules = require('cdn.waf.rules')
local auto_ban = require('cdn.waf.ban')
local firewall = require('cdn.cc.firewall')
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

-- ---- facts for the rule libraries ----

local function as_list(value)
    if type(value) == 'table' then return value end
    if value == nil or value == true then return nil end
    return { tostring(value) }
end

local function lists_of(map)
    local out = {}
    for name, value in pairs(map or {}) do out[name] = as_list(value) end
    return out
end

local function parse_cookies(header)
    local out = {}
    if type(header) == 'table' then header = table.concat(header, ';') end
    for pair in (header or ''):gmatch('[^;]+') do
        local name, value = pair:match('^%s*([^=%s]+)%s*=%s*(.-)%s*$')
        if name then
            out[name] = out[name] or {}
            out[name][#out[name] + 1] = value
        end
    end
    return out
end

local BODY_FACT_LIMIT = 1048576

-- facts_of gathers what a rule may read. Headers, arguments, cookies and the body are read only
-- when a rule asks for them. The body fact is the text of a body that is neither a file upload nor binary.
local function facts_of(info, ip)
    local geo = require('cdn.geo').attach(ip)
    local type_of = (info.content_type or ''):lower()
    local function read_body()
        if type_of:find('^multipart/') or type_of:find('^application/octet%-stream') then return nil end
        return (info.body(BODY_FACT_LIMIT))
    end
    return {
        host = ngx.var.host, scheme = ngx.var.scheme, method = info.method, uri = ngx.var.request_uri, path = info.path, ip = ip,
        country = geo.country, province = geo.province, city = geo.city, isp = geo.isp, asn = geo.asn and tostring(geo.asn) or nil,
        tls_fingerprint = ngx.ctx.cdn_tls_fingerprint,
        headers = function() return lists_of(info.headers) end,
        cookies = function() return parse_cookies(info.headers.cookie) end,
        args = function()
            local merged = lists_of(ngx.req.get_uri_args(100))
            if type_of:find('^application/x%-www%-form%-urlencoded') then
                ngx.req.read_body()
                for name, value in pairs(lists_of(ngx.req.get_post_args(100))) do
                    merged[name] = merged[name] or {}
                    for _, v in ipairs(value) do merged[name][#merged[name] + 1] = v end
                end
            end
            return merged
        end,
        body = read_body,
    }
end

-- answer ends a request a library rule refused, the way the rule says. R-WAF-04
local function answer(response)
    ngx.ctx.cdn_blocked_by = 'WAF'
    local status = response.status
    if status == 403 then return require('cdn.error_page').respond('waf') end
    ngx.ctx.cdn_billable, ngx.ctx.cdn_blocked = false, true
    if status == 301 or status == 302 or status == 307 then return ngx.redirect(response.location, status) end
    return ngx.exit(status)
end

local function count_block(site, ip, waf)
    if not (waf.auto_ban and waf.auto_ban.enabled) or not ip then return end
    auto_ban.record(ngx.shared.cdn_cc, firewall.config(policy.value), site.id, ip, waf.auto_ban, math.floor(ngx.now()))
end

-- run returns true when the request was answered here. Order: a banned address, the allow rules,
-- the rule libraries, the built-in modules. / R-WAF-01
function M.run(site, request)
    local waf = site.waf
    if not waf or not waf.enabled then return false end
    local section = policy.value.firewall and policy.value.firewall.waf
    if section and not section.enabled then return false end
    local ip = request and request.ip
    if ip and waf.auto_ban and waf.auto_ban.enabled and auto_ban.refused(ngx.shared.cdn_cc, site.id, ip) then
        ngx.ctx.cdn_blocked_by = 'WAF'
        require('cdn.error_page').respond('waf')
        return true
    end
    local info = request_of()
    local events = {}
    if (waf.allow and #waf.allow > 0) or (waf.libraries and #waf.libraries > 0) then
        local outcome = rules.evaluate(waf, policy.value.waf_libraries, facts_of(info, ip), ngx.now())
        for _, e in ipairs(outcome.events) do events[#events + 1] = e end
        if outcome.verdict == 'pass' then
            if #events > 0 then ngx.ctx.cdn_waf = events end
            return false
        elseif outcome.verdict == 'block' then
            ngx.ctx.cdn_waf = events
            count_block(site, ip, waf)
            answer(outcome.response)
            return true
        end
    end
    local settings = engine.settings(waf)
    local blocked = false
    if #settings.active > 0 then
        local result = engine.inspect(settings, engine.limits(section), info, deps)
        for _, e in ipairs(result.events) do events[#events + 1] = e end
        blocked = result.action == 'block'
    end
    if #events > 0 then ngx.ctx.cdn_waf = events end
    if not blocked then return false end
    count_block(site, ip, waf)
    ngx.ctx.cdn_blocked_by = 'WAF'
    require('cdn.error_page').respond('waf')
    return true
end

return M
