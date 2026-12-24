-- M4-06/U-065: entry and final-origin hops are deliberately separate.
local policy = require('cdn.policy')
local cache = require('cdn.cache')
local select = require('cdn.l2_select')
local l2 = require('cdn.l2')
local rules = require('cdn.site_rules')
local M = {}
-- A slice subrequest has its own ngx.ctx: keep what its balancer needs by request id. / R-SITE-06
local sliced = {}

function M.request()
    local request, node = cache.request(), policy.value.node
    if node.type == 'L2' then
        local peer = ngx.var.realip_remote_addr or ngx.var.remote_addr
        local headers = ngx.req.get_headers()
        if not select.authorized(node.l2_policy.trusted_l1, peer, headers['x-cdn-l1']) then return nil end
        local client = select.canonical_ip(headers['x-cdn-client-ip'])
        if not client then return nil end
        local method, bypass = headers['x-cdn-request-method'], headers['x-cdn-cache-bypass']
        if type(method) ~= 'string' or not method:match("^[!#$%%&'*+%.%^_`|~%w%-]+$")
            or (bypass ~= '0' and bypass ~= '1') then return nil end
        request.ip, request.variables.remote_addr = client, client
        request.method, request.variables.request_method = method, method
        request.inherited_bypass = bypass == '1'
    end
    return request
end

function M.decision(site, request)
    if request.inherited_bypass then return nil end
    -- M6-03: WebSocket upgrades always use the uncached location.
    if rules.websocket(site.advanced, ngx.var.http_upgrade) then return nil end
    return cache.current(site.cache, request)
end

function M.dispatch()
    local site = require('cdn.router').resolve()
    if not site then return require('cdn.router').reject() end
    local request = M.request()
    if not request then return require('cdn.error_page').respond('403') end
    local decision = M.decision(site, request)
    return ngx.exec('@cdn_site_' .. site.id .. '_' .. (decision and decision.index or 0))
end

-- R-PKG-08: billed traffic is what visitors receive. A second layer only answers entry nodes, so
-- its transfer stays in the raw counters and out of the billed bytes.
function M.account(node)
    if node.type == 'L2' then ngx.ctx.cdn_billable = false end
end

function M.access(site)
    if policy.value.schema_version ~= 2 then return end
    local request, node = M.request(), policy.value.node
    if not request then return require('cdn.error_page').respond('403') end
    M.account(node)
    request.raw_host, request.sni = ngx.var.http_host, ngx.var.ssl_server_name
    ngx.req.clear_header('X-CDN-L1')
    ngx.req.clear_header('X-CDN-Client-IP')
    ngx.req.clear_header('X-CDN-Request-Method')
    ngx.req.clear_header('X-CDN-Cache-Bypass')
    ngx.req.clear_header('X-Cache-Status')
    ngx.req.clear_header('Via')
    -- M6-03: redirects, hotlink and origin request headers act once, on the client-facing node.
    if node.type == 'L1' and rules.access(site, request) then return end
    -- M7-02: ACL, then CC; both answer on the client-facing node only.
    if node.type == 'L1' and require('cdn.cc.access').run(site, request) then return end
    if rules.websocket(site.advanced, ngx.var.http_upgrade) then
        ngx.var.cdn_ws_upgrade, ngx.var.cdn_ws_connection = 'websocket', 'upgrade'
    end
    local decision = M.decision(site, request)
    ngx.ctx.cdn_sliced = decision and decision.rule.slice or nil
    ngx.var.cdn_cache_bypass = decision and '0' or '1'
    ngx.var.cdn_cache_key = decision and cache.key(site.id, decision, request) or ''
    local hop, planned
    if node.type == 'L1' and site.l2_config_id ~= '' then
        local config = assert(l2.configs[site.l2_config_id])
        if config.mode == 'GLOBAL' or decision then
            local pool = l2.pool(config, ngx.shared.cdn_l2)
            if #pool > 0 then
                -- Only balancer_by_lua runs for a real upstream request. Local native HITs
                -- must not consume an RR position or claim an L2 hop. / U-065.
                hop = select.hop(l2.nodes[pool[1].node_id], request)
                hop.target, hop.node_id, planned = 'cdn_l2_' .. site.id, nil, true
                ngx.ctx.cdn_l2_config, ngx.ctx.cdn_l2_pool = site.l2_config_id, pool
                ngx.ctx.cdn_l2_request = request
            end
        end
    end
    if not hop then hop = select.origin(site, request) end
    ngx.ctx.cdn_l2_selected = hop.node_id
    ngx.ctx.cdn_proxy_allowed = true
    ngx.var.cdn_proxy_scheme, ngx.var.cdn_proxy_target = hop.scheme, hop.target
    ngx.var.cdn_proxy_host, ngx.var.cdn_proxy_sni = hop.host, hop.sni
    ngx.var.cdn_l1_identity = planned and node.id or ''
    ngx.var.cdn_client_ip = planned and request.ip or ''
    ngx.var.cdn_request_method = planned and request.method or ''
    ngx.var.cdn_hop_cache_bypass = planned and (decision and '0' or '1') or ''
    if planned and decision and decision.rule.slice then
        sliced[ngx.var.request_id] = { cdn_l2_config = ngx.ctx.cdn_l2_config,
            cdn_l2_request = request, cdn_l2_pool = ngx.ctx.cdn_l2_pool }
    end
end

function M.finish()
    if next(sliced) then sliced[ngx.var.request_id or ''] = nil end
end

-- An empty file has no first slice: the origin answers 416 to it although the visitor
-- asked for no range. Answer with the empty file instead. / R-SITE-06
local function empty_file()
    if not ngx.ctx.cdn_sliced or ngx.var.http_range or not (ngx.var.upstream_status or ''):find('416$') then return end
    ngx.status, ngx.ctx.cdn_empty = 200, true
    ngx.header['Content-Range'], ngx.header['Content-Type'] = nil, nil
    ngx.header['Content-Length'] = 0
end

-- Body filter of sliced locations: drops the error text of an empty file, and counts the
-- origin bytes of the second and later slices (the log phase only sees the first).
function M.slice_body()
    if not ngx.is_subrequest then
        if ngx.ctx.cdn_empty then ngx.arg[1] = '' end
        return
    end
    if ngx.arg[1] == '' then return end
    local status = ngx.var.upstream_cache_status
    if status ~= 'MISS' and status ~= 'EXPIRED' and status ~= 'BYPASS' then return end
    ngx.var.cdn_slice_bytes = (tonumber(ngx.var.cdn_slice_bytes) or 0) + #ngx.arg[1]
end

function M.balance()
    local ctx = ngx.ctx
    if not ctx.cdn_l2_config then
        for key, value in pairs(assert(sliced[ngx.var.request_id], 'L2_SLICE_PLAN_MISSING')) do ctx[key] = value end
    end
    local target = assert(l2.choose(ctx.cdn_l2_config, ctx.cdn_l2_request, ctx.cdn_l2_pool))
    local ok, err = require('ngx.balancer').set_current_peer(target.main_ip, ctx.cdn_l2_request.port)
    assert(ok, err)
    ctx.cdn_l2_selected = target.id
end

function M.headers()
    -- Slice subrequests send no headers, and share the request's variables.
    if ngx.is_subrequest then return end
    if not policy.value or policy.value.schema_version ~= 2 then return end
    ngx.header['X-CDN-L1'] = nil
    ngx.header['X-CDN-Client-IP'] = nil
    ngx.header['X-CDN-Request-Method'] = nil
    ngx.header['X-CDN-Cache-Bypass'] = nil
    ngx.header['X-Cache-Status'], ngx.header['Via'] = nil, nil
    ngx.var.cdn_l2_node_id = ''
    if not ngx.ctx.cdn_proxy_allowed then return end
    empty_file()
    if policy.value.node.type == 'L1' then rules.headers(ngx.ctx.cdn_resource) end
    local selected = ngx.ctx.cdn_l2_selected
    local cache_status, via = select.headers(policy.value.node.type, policy.value.node.id,
        ngx.var.upstream_cache_status, selected, ngx.var.upstream_http_x_cache_status)
    ngx.header['X-Cache-Status'], ngx.header['Via'] = cache_status, via
    if selected and via:find(', L2:', 1, true) then ngx.var.cdn_l2_node_id = selected end
end
return M
