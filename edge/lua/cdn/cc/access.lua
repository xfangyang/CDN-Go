-- M7-02: the access-phase glue for a site's ACL and CC rules. It only translates between
-- Nginx and the pure modules (matcher, engine, challenge); every decision is made there.
-- Runs on the client-facing node, after redirects and hotlink checks and before the
-- request is routed to the origin. / R-ACL-01, R-CC-01, R-CC-02, R-CC-03
local matcher = require('cdn.cc.matcher')
local engine = require('cdn.cc.engine')
local challenge = require('cdn.cc.challenge')
local cookie = require('cdn.cc.cookie')
local pages = require('cdn.cc.pages')
local handlers = require('cdn.cc.handlers')
local url_auth = require('cdn.cc.url_auth')
local firewall = require('cdn.cc.firewall')
local crawler = require('cdn.cc.crawler')
local iplist = require('cdn.cc.iplist')
local window = require('cdn.cc.window')
local policy = require('cdn.policy')
-- Preloaded with the rest: workers cannot read the runtime tree later; absent under busted.
local random_loaded, resty_random = pcall(require, 'resty.random')
if not random_loaded then resty_random = nil end
local M = {}

-- var reads an Nginx variable, nil when it is not defined in this configuration.
local function var(name)
    local value = ngx.var[name]
    if value == nil or value == '' then return nil end
    return value
end

-- with_defaults fills what the site leaves unset from the global settings: the time a verified
-- client stays verified. The result is kept on the site, one per global setting. / §9.12, R-CC-03
local function with_defaults(cc, fw)
    if (cc.whitelist_seconds or 0) > 0 then return cc end
    local seconds = fw and fw.whitelist_seconds or 21600
    if not cc.defaulted or cc.defaulted.whitelist_seconds ~= seconds then
        cc.defaulted = setmetatable({ whitelist_seconds = seconds }, { __index = cc })
    end
    return cc.defaulted
end

M.with_defaults = with_defaults

-- facts gathers what conditions and challenges need from the request. Geographic and
-- TLS facts are filled in by the node when it has them (R-CC-06); a missing fact never
-- matches a positive condition.
function M.facts(site, request)
    local geo = ngx.ctx.cdn_geo or {}
    return {
        site_id = site.id, site_hosts = site.hosts, ip = request.ip, host = ngx.var.host, uri = ngx.var.request_uri,
        uri_path = ngx.var.uri, method = ngx.req.get_method(), ua = var('http_user_agent'), referer = var('http_referer'),
        country = geo.country, asn = geo.asn, province = geo.province, city = geo.city, isp = geo.isp,
        http_version = var('server_protocol'), accept_language = var('http_accept_language'),
        tls_fingerprint = var('cdn_tls_fingerprint'), headers = ngx.req.get_headers(),
        cookie_header = var('http_cookie'), secure = ngx.var.scheme == 'https',
        back = ngx.var.request_uri,
    }
end

function M.env()
    return {
        now = ngx.now(), dict = ngx.shared.cdn_cc,
        regex = function(subject, pattern) return ngx.re.find(subject, pattern, 'jo') ~= nil end,
        crc32 = ngx.crc32_short,
        random = function(n)
            local bytes = resty_random.bytes(n, true)
            assert(bytes, 'CC_RANDOM_UNAVAILABLE')
            return bytes
        end,
        handlers = handlers, pool_dir = ngx.var.cdn_cc_dir, md5 = ngx.md5,
    }
end

local function answer(status, headers, body)
    ngx.ctx.cdn_billable = false
    ngx.status = status
    for name, value in pairs(headers or {}) do ngx.header[name] = value end
    if body then ngx.print(body) end
    return ngx.exit(status)
end

local function redirect(location, set_cookie)
    ngx.ctx.cdn_billable = false
    if set_cookie then ngx.header['Set-Cookie'] = set_cookie end
    ngx.header['Cache-Control'] = 'no-store, private'
    return ngx.redirect(location, 302)
end

-- submit handles the challenge form. A right answer sets the verification cookie; either
-- way the client goes back to the page it asked for, where the next request is judged
-- afresh (a wrong answer has then used up one allowed failure).
local function submit(site, request)
    local cc = with_defaults(site.cc, firewall.config(policy.value))
    if ngx.req.get_method() ~= 'POST' then return answer(405, { Allow = 'POST' }) end
    local length = tonumber(ngx.var.content_length)
    if not length or length > 4096 then return answer(413) end
    ngx.req.read_body()
    local form = ngx.req.get_post_args(8) or {}
    local facts = M.facts(site, request)
    local back = challenge.back_target(form.back)
    local header = engine.verify(M.env(), cc, facts, form.token, form.answer)
    return redirect(back, header)
end

-- block ends a request the CC rules decided to refuse. R-CC-02
local function block(site, rule, fw)
    ngx.ctx.cdn_blocked_by = 'CC'
    ngx.ctx.cdn_cc_rule = rule and rule.id
    if firewall.effective_block_mode(fw, site.cc) == 'DROP' then
        ngx.ctx.cdn_billable, ngx.ctx.cdn_blocked = false, true
        return ngx.exit(444)
    end
    return require('cdn.error_page').respond('ban')
end

-- show answers a request with the page of the challenge the engine chose.
local function show(site, facts, pending, env)
    local kind = pending.type
    if kind == 'REDIRECT302' then
        return redirect(facts.uri, challenge.pending_header(env, site.cc, facts))
    end
    local status, headers, body, wanted = challenge.render(env, site.cc, facts, kind)
    if wanted and ngx.log then
        -- The Agent has not prepared pictures for this type yet; the visitor got a weaker challenge.
        ngx.log(ngx.WARN, 'cc challenge pool missing, kind=', wanted, ' site=', tostring(site.id))
    end
    if not status then
        status, headers = 503, { ['Content-Type'] = 'text/html; charset=utf-8' }
        body = pages.blocked(pages.language(facts.accept_language))
    end
    ngx.ctx.cdn_blocked_by = 'CC'
    return answer(status, headers, body)
end

-- acl applies the site's ACL. A denied request gets the 403 page. / R-ACL-01
function M.acl(site, request)
    local acl = site.acl
    if not acl then return false end
    local action = matcher.decide(acl.rules, acl.default_action, M.facts(site, request), M.env().regex)
    if action ~= 'DENY' then return false end
    ngx.ctx.cdn_blocked_by = 'ACL'
    require('cdn.error_page').respond('403')
    return true
end

-- remember records a ban, so the client's next requests are refused without running the rules. / R-CC-02
local function remember(site, request, fw, rule)
    local seconds = firewall.ban_seconds(fw, site.cc)
    firewall.punish(ngx.shared.cdn_cc, fw, site.id, request.ip, seconds, rule and rule.id, math.floor(ngx.now()))
end

-- crawler_action is what a verified search engine crawler gets; one that is not verified (yet)
-- is a normal client, and the Agent is asked to check it. / R-CC-08
local function crawler_action(cc, facts)
    local name = crawler.claimed(facts.ua)
    if not name then return nil end
    local dict = ngx.shared.cdn_cc
    local status = crawler.status(dict, name, facts.ip)
    if status == 'unknown' then
        crawler.request(dict, name, facts.ip)
        return nil
    end
    return status == 'verified' and cc.crawler or nil
end

-- site_lists compiles the site's own address lists once. / §9.12
local function site_lists(cc)
    if not cc.compiled then
        cc.compiled = { whitelist = iplist.compile(cc.whitelist), blacklist = iplist.compile(cc.blacklist) }
    end
    return cc.compiled
end

-- exception returns the first custom exception rule the request matches. / §9.12
local function exception(cc, facts, env)
    for _, rule in ipairs(cc.exceptions or {}) do
        if matcher.matches(rule.conditions, facts, env.regex) then return rule end
    end
    return nil
end

-- switch_event queues the moment a site's group was swapped, for the node's reports. / §9.12 自动切换
local SWITCH_SECONDS = 300

local function switch_event(dict, site, now)
    local length = dict:rpush('switch_events', tostring(site.id) .. '|' .. tostring(now))
    if length and length > 200 then dict:lpop('switch_events') end
end

-- effective picks the rule group in force: the site's, or the other one for five minutes
-- after the site's request rate went above the set value. / §9.12 自动切换
local function effective(site, cc, env)
    local switch = cc.switch
    if not switch then return cc end
    local dict, key = env.dict, 'switch:' .. tostring(site.id)
    if not dict:get(key) then
        local rate = window.hit(dict, 'swq:' .. tostring(site.id), 1, env.now)
        if rate <= switch.qps then return cc end
        dict:set(key, '1', SWITCH_SECONDS)
        switch_event(dict, site, math.floor(env.now))
    end
    if not switch.view then switch.view = setmetatable({ group = switch.group }, { __index = cc }) end
    return switch.view
end

-- run_cc returns true when the request was answered by the lists, the ACL or the CC rules.
local function run_cc(site, request)
    local fw = firewall.config(policy.value)
    if fw and fw.enabled and firewall.blacklisted(fw, request.ip) then
        -- 全局黑名单: refused on every site of the node, before anything else.
        block(site, nil, fw)
        return true
    end
    local lists = site.cc and site_lists(site.cc)
    if lists and iplist.has(lists.blacklist, request.ip) then
        block(site, nil, fw)
        return true
    end
    if M.acl(site, request) then return true end
    local cc = site.cc
    if not cc then return false end
    cc = with_defaults(cc, fw)
    if fw and (not fw.enabled or firewall.whitelisted(fw, request.ip)) then return false end
    if iplist.has(lists.whitelist, request.ip) then return false end
    local banned_by = firewall.banned(ngx.shared.cdn_cc, site.id, request.ip)
    if banned_by and ngx.var.uri ~= challenge.ENDPOINT then
        block(site, banned_by ~= '-' and { id = banned_by } or nil, fw)
        return true
    end
    if ngx.var.uri == challenge.ENDPOINT then
        submit(site, request)
        return true
    end
    local env, facts = M.env(), M.facts(site, request)
    local custom = exception(cc, facts, env)
    if custom and custom.action == 'ALLOW' then return false end
    if custom then
        local rule = { id = 'x' .. tostring(custom.id) }
        remember(site, request, fw, rule)
        block(site, rule, fw)
        return true
    end
    local verdict = cc.crawler and crawler_action(cc, facts)
    if verdict == 'ALLOW' then return false end
    if verdict == 'BLOCK' then
        block(site, nil, fw)
        return true
    end
    local signed = url_auth.names(cc)
    if #signed > 0 then
        -- The signature parameters are read for URL_AUTH and kept out of the logs, matched or not. / §9.12
        facts.args = ngx.req.get_uri_args(100)
        ngx.ctx.cdn_redact_params = signed
    end
    local decision = engine.evaluate(env, effective(site, cc, env), facts)
    if #decision.logs > 0 then ngx.ctx.cdn_cc_logs = decision.logs end
    if decision.kind == 'deny' then
        -- An invalid or missing URL signature: this request is refused, the client is not banned yet.
        ngx.ctx.cdn_blocked_by = 'CC'
        ngx.ctx.cdn_cc_rule = decision.rule and decision.rule.id
        require('cdn.error_page').respond('403')
        return true
    elseif decision.kind == 'block' then
        remember(site, request, fw, decision.rule)
        block(site, decision.rule, fw)
        return true
    elseif decision.kind == 'challenge' then
        show(site, facts, decision.challenge, env)
        return true
    end
    if decision.grant then
        local value, seconds = cookie.issue(cc, site.id, request.ip, env.now)
        ngx.header['Set-Cookie'] = cookie.header(value, seconds,
            { domain = cc.cookie_domain, hosts = site.hosts, secure = facts.secure })
    end
    return false
end

-- run returns true when the request was answered here: first the lists, ACL and CC, then the WAF.
-- (An address the CC settings let through is still inspected by the WAF.) / §10.6, R-WAF-01
function M.run(site, request)
    if run_cc(site, request) then return true end
    return require('cdn.waf.access').run(site, request)
end

return M
