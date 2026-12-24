-- M4-06: Lua rejects unknown runtime fields as strictly as the signed Go consumer.
local json = require('cjson.safe')
local M = {}
local function keys(value, allowed)
    assert(type(value) == 'table', 'L2_POLICY_OBJECT_INVALID')
    for key in pairs(value) do assert(allowed[key], 'L2_POLICY_FIELD_UNKNOWN') end
end
local function integer(value, maximum)
    return type(value) == 'number' and value % 1 == 0 and value >= 1 and value <= maximum
end
local function present(value) return value ~= nil and value ~= json.null end
local function strings(values, valid)
    assert(type(values) == 'table', 'L2_POLICY_STRINGS_INVALID')
    local seen = {}
    for _, value in ipairs(values) do
        assert(type(value) == 'string' and not seen[value] and valid(value), 'L2_POLICY_STRING_INVALID')
        seen[value] = true
    end
end
local function label(value)
    return value ~= '' and not value:find('^%s') and not value:find('%s$') and not value:find('[%z\1-\31\127]')
end
local function address(value)
    if type(value) ~= 'string' or value:find('..', 1, true)
        or value:sub(1, 1) == '.' or value:sub(-1) == '.' then return false end
    local n, first = 0
    for part in value:gmatch('[^.]+') do
        if not part:match('^%d+$') or tonumber(part) > 255 or tostring(tonumber(part)) ~= part then return false end
        n, first = n + 1, first or tonumber(part)
    end
    return n == 4 and first > 0 and first ~= 127 and first < 224 and value:sub(1, 8) ~= '169.254.'
end
local function endpoint(value, hostname)
    return address(value) or type(value) == 'string' and value:sub(1, 2) ~= '*.' and hostname(value)
end

local function text(value, maximum)
    return type(value) == 'string' and #value <= maximum and not value:find('[%z\1-\31\127]')
end
local function list(value, maximum)
    assert(type(value) == 'table' and #value <= maximum, 'SITE_ADVANCED_INVALID')
    for key in pairs(value) do assert(integer(key, maximum), 'SITE_ADVANCED_INVALID') end
    return value
end
-- M6-03 A3: pool methods, and the ones Nginx runs without backup servers.
local LOAD_METHODS = { ROUND_ROBIN = true, IP_HASH = true, URL_HASH = true, LEAST_CONN = true, RANDOM = true }
local NO_BACKUP = { IP_HASH = true, URL_HASH = true, RANDOM = true }
local TLS = { ['TLSv1'] = true, ['TLSv1.1'] = true, ['TLSv1.2'] = true, ['TLSv1.3'] = true }
local function protocols(values)
    if type(values) ~= 'table' or #values < 1 or #values > 4 then return false end
    local seen = {}
    for key, value in pairs(values) do
        if type(key) ~= 'number' or not TLS[value] or seen[value] then return false end
        seen[value] = true
    end
    return true
end
local function seconds(value, maximum)
    return not present(value) or integer(value, maximum)
end
local function advanced(a)
    keys(a, { websocket = true, hotlink = true, redirects = true, request_headers = true,
        response_headers = true, error_pages = true, gzip = true, upload_limit_mb = true, cors = true })
    -- M6-03 A3: request and transfer options, absent unless set.
    if present(a.gzip) then
        keys(a.gzip, { types = true })
        assert(#list(a.gzip.types, 32) >= 1, 'SITE_ADVANCED_INVALID')
        for _, t in ipairs(a.gzip.types) do
            assert(text(t, 128) and t:match('^[a-z0-9][a-z0-9.+-]*/[a-z0-9*][a-z0-9.+*-]*$'), 'SITE_ADVANCED_INVALID')
        end
    end
    if present(a.upload_limit_mb) then
        assert(integer(a.upload_limit_mb, 10240), 'SITE_ADVANCED_INVALID')
    end
    if present(a.cors) then
        local c = a.cors
        keys(c, { origins = true, methods = true, headers = true, credentials = true, max_age = true })
        assert(#list(c.origins, 50) >= 1 and #list(c.methods, 7) >= 1 and type(c.credentials) == 'boolean'
            and type(c.max_age) == 'number' and c.max_age % 1 == 0 and c.max_age >= 0 and c.max_age <= 86400,
            'SITE_ADVANCED_INVALID')
        for _, o in ipairs(c.origins) do
            assert(o == '*' and not c.credentials or text(o, 260) and o:match('^https?://[a-z0-9.:%[%]-]+$'),
                'SITE_ADVANCED_INVALID')
        end
        for _, m in ipairs(c.methods) do
            local known = { GET = 1, POST = 1, PUT = 1, DELETE = 1, PATCH = 1, HEAD = 1, OPTIONS = 1 }
            assert(known[m], 'SITE_ADVANCED_INVALID')
        end
        for _, h in ipairs(list(c.headers, 32)) do
            assert(text(h, 64) and h:match('^[%w-]+$'), 'SITE_ADVANCED_INVALID')
        end
    end
    assert(type(a.websocket) == 'boolean', 'SITE_ADVANCED_INVALID')
    if present(a.hotlink) then
        keys(a.hotlink, { mode = true, domains = true, allow_empty = true })
        assert((a.hotlink.mode == 'ALLOW' or a.hotlink.mode == 'DENY')
            and type(a.hotlink.allow_empty) == 'boolean', 'SITE_ADVANCED_INVALID')
        for _, d in ipairs(list(a.hotlink.domains, 100)) do
            assert(text(d, 253) and d:match('^[%*%.a-z0-9-]+$'), 'SITE_ADVANCED_INVALID')
        end
    end
    for _, r in ipairs(list(a.redirects, 50)) do
        keys(r, { host = true, pattern = true, target = true, code = true, keep_path = true })
        assert(text(r.host, 260) and text(r.pattern, 512) and text(r.target, 2048)
            and r.target:match('^https?://[^/]') and (r.code == 301 or r.code == 302)
            and type(r.keep_path) == 'boolean', 'SITE_ADVANCED_INVALID')
    end
    for _, field in ipairs({ 'request_headers', 'response_headers' }) do
        for _, h in ipairs(list(a[field], 20)) do
            keys(h, { name = true, value = true })
            assert(text(h.name, 64) and h.name:match('^[%w-]+$') and text(h.value, 1024)
                and not h.name:lower():find('^x%-cdn%-'), 'SITE_ADVANCED_INVALID')
        end
    end
    local seen = {}
    for _, p in ipairs(list(a.error_pages, 2)) do
        keys(p, { code = true, html = true })
        assert((p.code == '404' or p.code == '50x') and not seen[p.code] and type(p.html) == 'string'
            and p.html ~= '' and #p.html <= 65536, 'SITE_ADVANCED_INVALID')
        seen[p.code] = true
    end
end

local function condition(value, id, depth)
    assert(depth <= 16, 'L2_CONDITION_DEPTH')
    keys(value, { area_id = true, is_overseas = true, labels = true, all = true, any = true })
    local count = 0
    for name, item in pairs(value) do
        count = count + 1
        if name == 'area_id' then
            keys(item, { eq = true, ['in'] = true })
            assert((item.eq == nil) ~= (item['in'] == nil), 'L2_CONDITION_AREA')
            if item.eq then assert(id(item.eq), 'L2_CONDITION_AREA') end
            if item['in'] then assert(#item['in'] > 0); strings(item['in'], id) end
        elseif name == 'is_overseas' then assert(type(item) == 'boolean', 'L2_CONDITION_OVERSEAS')
        elseif name == 'labels' then
            keys(item, { all = true, any = true })
            assert((item.all == nil) ~= (item.any == nil), 'L2_CONDITION_LABELS')
            local values = item.all or item.any
            assert(type(values) == 'table' and #values > 0, 'L2_CONDITION_LABELS')
            strings(values, label)
        else
            assert(type(item) == 'table' and #item > 0, 'L2_CONDITION_COMBINATION')
            for _, child in ipairs(item) do condition(child, id, depth + 1) end
        end
    end
    assert(count == 1, 'L2_CONDITION_UNION')
end

local function cache(value)
    keys(value, { rules = true })
    assert(type(value.rules) == 'table', 'CACHE_RULES_INVALID')
    local variables = { request_method = true, request_uri = true, uri = true, host = true,
        scheme = true, remote_addr = true, http_user_agent = true, http_referer = true,
        http_cookie = true, http_authorization = true }
    for _, rule in ipairs(value.rules) do
        keys(rule, { scope = true, value = true, ttl_seconds = true, ignore_query = true, bypass = true,
            force = true, ignore_vary = true, slice = true })
        assert((rule.force == nil or type(rule.force) == 'boolean')
            and (rule.ignore_vary == nil or type(rule.ignore_vary) == 'boolean')
            and (rule.slice == nil or type(rule.slice) == 'boolean'), 'CACHE_RULE_INVALID')
        assert(integer(rule.ttl_seconds, 4294967295) and type(rule.ignore_query) == 'boolean'
            and type(rule.value) == 'string' and type(rule.bypass) == 'table', 'CACHE_RULE_INVALID')
        if rule.scope == 'ALL' or rule.scope == 'HOME' then assert(rule.value == '', 'CACHE_VALUE_INVALID')
        elseif rule.scope == 'PATH' or rule.scope == 'DIRECTORY' then
            assert(rule.value:sub(1, 1) == '/' and not rule.value:find('[?%z\r\n#]'), 'CACHE_VALUE_INVALID')
            if rule.scope == 'DIRECTORY' then assert(rule.value:sub(-1) == '/', 'CACHE_VALUE_INVALID') end
        elseif rule.scope == 'SUFFIX' then
            assert(#rule.value > 1 and rule.value:sub(1, 1) == '.'
                and not rule.value:find('[/\\?\r\n\t #]'), 'CACHE_VALUE_INVALID')
        else error('CACHE_SCOPE_INVALID') end
        for _, bypass in ipairs(rule.bypass) do
            keys(bypass, { field = true, name = true, pattern = true })
            assert(type(bypass.name) == 'string' and type(bypass.pattern) == 'string'
                and bypass.pattern ~= '' and not bypass.pattern:find('[^ -~]')
                and not bypass.pattern:find('(?', 1, true), 'CACHE_PATTERN_INVALID')
            for escaped in bypass.pattern:gmatch('\\(.)') do
                assert(('\\.^$*+?{}[]()|/-'):find(escaped, 1, true), 'CACHE_PATTERN_INVALID')
            end
            local _, _, err = ngx.re.find('', bypass.pattern, 'jou')
            assert(not err, 'CACHE_PATTERN_INVALID')
            if bypass.field == 'ARG' then assert(bypass.name:match('^[A-Za-z0-9_.-]+$'), 'CACHE_ARG_INVALID')
            elseif bypass.field == 'VARIABLE' then assert(variables[bypass.name], 'CACHE_VARIABLE_INVALID')
            else
                assert(({ REQUEST_URI = true, URI = true, IP = true, PROTOCOL = true,
                    HOST = true })[bypass.field] and bypass.name == '', 'CACHE_BYPASS_INVALID')
            end
        end
    end
end

function M.validate(value, id, hostname)
    assert(value.node.type == 'L1' or value.node.type == 'L2', 'L2_NODE_TYPE_INVALID')
    local node = value.node.l2_policy
    keys(node, { context = true, trusted_l1 = true, trusted_ca_pem = true })
    keys(node.context, { area_id = true, is_overseas = true, labels = true })
    assert(id(node.context.area_id) and node.context.area_id == value.node.area_id
        and type(node.context.is_overseas) == 'boolean' and type(node.trusted_ca_pem) == 'string'
        and type(node.trusted_l1) == 'table', 'L2_NODE_POLICY_INVALID')
    strings(node.context.labels, label)
    local peer_ids, ips = {}, {}
    for _, peer in ipairs(node.trusted_l1) do
        keys(peer, { id = true, ips = true })
        assert(id(peer.id) and not peer_ids[peer.id] and type(peer.ips) == 'table' and #peer.ips > 0,
            'L2_TRUSTED_PEER_INVALID')
        peer_ids[peer.id] = true
        strings(peer.ips, function(ip)
            if not address(ip) or ips[ip] then return false end
            ips[ip] = true
            return true
        end)
    end
    assert(value.node.type ~= 'L1' or #node.trusted_l1 == 0, 'L2_TRUSTED_PEER_INVALID')
    -- M6-09: streams only reach entry (L1) nodes; listeners come from Nginx.
    assert(#value.streams == 0 or value.node.type == 'L1', 'L2_STREAM_UNSUPPORTED')
    for _, stream in ipairs(value.streams) do
        assert(type(stream.origins) == 'table' and #stream.origins > 0
            and (stream.balance == 'ROUND_ROBIN' or stream.balance == 'HASH_CLIENT_IP')
            and type(stream.proxy_protocol) == 'boolean' and type(stream.acl) == 'table'
            and type(stream.conn_limit_per_ip) == 'number' and stream.conn_limit_per_ip >= 0
            and stream.conn_limit_per_ip % 1 == 0, 'STREAM_POLICY_INVALID')
        for _, origin in ipairs(stream.origins) do
            keys(origin, { ip = true, port = true, weight = true })
            assert(address(origin.ip) and integer(origin.port, 65535) and integer(origin.weight, 100),
                'STREAM_ORIGIN_INVALID')
        end
        for _, rule in ipairs(stream.acl) do
            keys(rule, { cidr = true, action = true })
            assert(type(rule.cidr) == 'string' and (rule.action == 'ALLOW' or rule.action == 'DENY'),
                'STREAM_ACL_INVALID')
        end
    end
    local configs, nodes, certs = {}, {}, {}
    if present(value.l2) then
        assert(value.node.type == 'L1', 'L2_RECURSIVE_ROUTING')
        keys(value.l2, { configs = true, nodes = true })
        assert(type(value.l2.configs) == 'table' and type(value.l2.nodes) == 'table', 'L2_SNAPSHOT_INVALID')
        for _, member in ipairs(value.l2.nodes) do
            keys(member, { id = true, main_ip = true, probe_port = true, available = true })
            assert(id(member.id) and not nodes[member.id] and address(member.main_ip)
                and integer(member.probe_port, 65535) and type(member.available) == 'boolean', 'L2_NODE_INVALID')
            nodes[member.id] = true
        end
        for _, config in ipairs(value.l2.configs) do
            keys(config, { id = true, mode = true, load_method = true, members = true })
            assert(id(config.id) and not configs[config.id] and (config.mode == 'GLOBAL' or config.mode == 'CACHE_ONLY')
                and (config.load_method == 'ROUND_ROBIN' or config.load_method == 'URL_HASH')
                and type(config.members) == 'table', 'L2_CONFIG_INVALID')
            configs[config.id] = true
            local weights = {}
            for _, member in ipairs(config.members) do
                keys(member, { node_id = true, weight = true, condition = true })
                assert(nodes[member.node_id] and integer(member.weight, 100)
                    and (not weights[member.node_id] or weights[member.node_id] == member.weight), 'L2_MEMBER_INVALID')
                weights[member.node_id] = member.weight
                if present(member.condition) then
                    keys(member.condition, { version = true, match = true })
                    assert(member.condition.version == 1, 'L2_CONDITION_VERSION')
                    condition(member.condition.match, id, 0)
                end
            end
        end
    end
    assert(type(value.certificates) == 'table', 'L2_CERTIFICATES_INVALID')
    for _, cert in ipairs(value.certificates) do
        keys(cert, { id = true, certificate_pem = true, private_key_pem = true })
        assert(id(cert.id) and not certs[cert.id] and type(cert.certificate_pem) == 'string'
            and cert.certificate_pem ~= '' and type(cert.private_key_pem) == 'string'
            and cert.private_key_pem ~= '', 'L2_CERTIFICATE_INVALID')
        certs[cert.id] = true
    end
    for _, site in ipairs(value.sites) do
        keys(site.origin, { address = true, protocol = true, http_port = true, https_port = true,
            host_mode = true, fixed_host = true, servers = true, load_method = true, health_check = true,
            connect_timeout = true, read_timeout = true, keepalive = true, ssl_protocols = true })
        local origin = site.origin
        assert(seconds(origin.connect_timeout, 75) and seconds(origin.read_timeout, 3600)
            and (not present(origin.keepalive) or type(origin.keepalive) == 'boolean')
            and (not present(origin.ssl_protocols) or protocols(origin.ssl_protocols)), 'ORIGIN_TUNING_INVALID')
        -- M6-03 A3: optional health check; the Go signer enforces the rest.
        if present(origin.health_check) then
            local h = origin.health_check
            keys(h, { host = true, path = true, statuses = true })
            assert(text(h.host, 260) and not h.host:find('[%s/]') and text(h.path, 256) and h.path:sub(1, 1) == '/'
                and not h.path:find('[%s#]') and type(h.statuses) == 'table' and #h.statuses >= 1
                and #h.statuses <= 16, 'ORIGIN_HEALTH_INVALID')
            for _, code in ipairs(h.statuses) do
                assert(integer(code, 599) and code >= 100, 'ORIGIN_HEALTH_INVALID')
            end
        end
        -- M6-slice S4: optional weighted pool; the Go signer enforces the rest.
        if present(origin.servers) then
            assert(type(origin.servers) == 'table' and #origin.servers > 0
                and LOAD_METHODS[origin.load_method], 'ORIGIN_POOL_INVALID')
            local seen, primary = {}, nil
            for _, server in ipairs(origin.servers) do
                keys(server, { address = true, weight = true, backup = true })
                assert(endpoint(server.address, hostname) and not seen[server.address]
                    and integer(server.weight, 100) and type(server.backup) == 'boolean'
                    and not (server.backup and NO_BACKUP[origin.load_method]), 'ORIGIN_POOL_INVALID')
                seen[server.address] = true
                if not server.backup and not primary then primary = server.address end
            end
            assert(primary == origin.address, 'ORIGIN_POOL_INVALID')
        else
            assert(not present(origin.load_method), 'ORIGIN_POOL_INVALID')
        end
        assert(endpoint(origin.address, hostname) and integer(origin.http_port, 65535)
            and integer(origin.https_port, 65535) and ({ HTTP = true, HTTPS = true,
                FOLLOW_SCHEME = true, FOLLOW_SCHEME_PORT = true })[origin.protocol], 'ORIGIN_INVALID')
        assert(type(origin.fixed_host) == 'string', 'ORIGIN_HOST_INVALID')
        if origin.host_mode == 'FIXED' then
            assert(endpoint(origin.fixed_host:gsub(':%d+$', ''), hostname), 'ORIGIN_HOST_INVALID')
        else
            assert((origin.host_mode == 'REQUEST_HOST' or origin.host_mode == 'REQUEST_HOST_PORT')
                and origin.fixed_host == '', 'ORIGIN_HOST_INVALID')
        end
        cache(site.cache)
        -- M6-slice S6: HTTPS options are rendered by Nginx; Lua only checks the shape.
        if present(site.https) then
            keys(site.https, { force_https = true, redirect_port = true, hsts = true, http2 = true, http3 = true,
                ssl_protocols = true, ssl_ciphers = true, ocsp_stapling = true })
            local h = site.https
            assert((not present(h.http3) or type(h.http3) == 'boolean')
                and (not present(h.ocsp_stapling) or type(h.ocsp_stapling) == 'boolean')
                and (not present(h.ssl_protocols) or protocols(h.ssl_protocols))
                and (not present(h.ssl_ciphers) or text(h.ssl_ciphers, 1024)
                    and h.ssl_ciphers:match('^[%w:+!@=_.-]+$')), 'SITE_HTTPS_INVALID')
            assert(#site.https_ports > 0 and type(h.force_https) == 'boolean' and type(h.hsts) == 'boolean'
                and type(h.http2) == 'boolean' and type(h.redirect_port) == 'number', 'SITE_HTTPS_INVALID')
            if h.force_https then
                local found = false
                for _, port in ipairs(site.https_ports) do found = found or port == h.redirect_port end
                assert(found and #site.http_ports > 0, 'SITE_HTTPS_INVALID')
            else
                assert(h.redirect_port == 0, 'SITE_HTTPS_INVALID')
            end
        end
        -- M6-03 R2: 高级设置 shape; the Go signer enforces names, regexes and URLs.
        if present(site.advanced) then advanced(site.advanced) end
        assert(type(site.l2_config_id) == 'string' and (site.l2_config_id == '' or configs[site.l2_config_id]),
            'SITE_L2_REFERENCE_INVALID')
        assert(type(site.certificate_id) == 'string' and (#site.https_ports > 0) == (site.certificate_id ~= '')
            and (site.certificate_id == '' or certs[site.certificate_id]), 'SITE_CERTIFICATE_INVALID')
        assert(node.trusted_ca_pem ~= '' or origin.protocol ~= 'HTTPS' and (#site.https_ports == 0
            or site.l2_config_id == '' and origin.protocol ~= 'FOLLOW_SCHEME'
            and origin.protocol ~= 'FOLLOW_SCHEME_PORT'), 'TLS_TRUST_REQUIRED')
    end
end
return M
