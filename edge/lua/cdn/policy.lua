-- M3-05: master-time validation and immutable per-generation routing, shared counters stay intact.
local json = require('cjson.safe')
local M = {}
local function id(value)
    return type(value) == 'string' and value:match('^[1-9]%d*$')
        and (#value < 19 or (#value == 19 and value <= '9223372036854775807'))
end
local function ports(values)
    assert(type(values) == 'table', 'POLICY_PORTS_INVALID')
    local seen = {}
    for _, value in ipairs(values) do
        assert(type(value) == 'number' and value % 1 == 0 and value >= 1 and value <= 65535
            and not seen[value], 'POLICY_PORT_INVALID')
        seen[value] = true
    end
end
local function keys(value, allowed)
    assert(type(value) == 'table', 'POLICY_OBJECT_INVALID')
    for name in pairs(value) do assert(allowed[name], 'POLICY_FIELD_UNKNOWN') end
end
local function hostname(value)
    if type(value) ~= 'string' or #value > 253 or value ~= value:lower() then return false end
    local name = value:gsub('^%*%.', '')
    if not name:find('.', 1, true) or name:find('..', 1, true)
        or name:match('^%d+%.%d+%.%d+%.%d+$') then return false end
    for label in name:gmatch('[^.]+') do
        if #label > 63 or not label:match('^[a-z0-9][a-z0-9-]*[a-z0-9]$')
            and not label:match('^[a-z0-9]$') then return false end
    end
    return name:sub(1, 1) ~= '.' and name:sub(-1) ~= '.'
end
function M.validate(value)
    assert(type(value) == 'table' and (value.schema_version == 1 or value.schema_version == 2)
        and type(value.node) == 'table'
        and id(value.node.id), 'POLICY_INVALID')
    for _, name in ipairs({ 'sites', 'streams', 'error_pages' }) do
        assert(type(value[name]) == 'table', 'POLICY_COLLECTION_INVALID')
    end
    -- M7-04: present only when the operator configured the firewall.
    if value.firewall ~= nil then require('cdn.cc.schema').firewall(value.firewall) end
    -- M7-09: the rule libraries the sites refer to, by id.
    -- The bundle lists the libraries; the node keeps them by id. A list is turned into that table here, once,
    -- before anything reads it (an already indexed table passes through unchanged).
    if value.waf_libraries ~= nil then
        value.waf_libraries = require('cdn.waf.rules').index_libraries(value.waf_libraries)
        require('cdn.waf.rules').validate_libraries(value.waf_libraries)
    end
    local ids, domains, listens, package_limits = {}, {}, {}, {}
    for _, site in ipairs(value.sites) do
        local allowed = { id = true, user_id = true, user_package_id = true, hosts = true,
            http_ports = true, https_ports = true, disable_reasons = true, log_options = true }
        if value.schema_version == 2 then
            allowed.origin, allowed.cache, allowed.l2_config_id, allowed.certificate_id = true, true, true, true
            allowed.package_connection_limit, allowed.https, allowed.advanced = true, true, true
            -- M7-02: the site's ACL and CC settings, validated by cdn.cc.schema.
            allowed.acl, allowed.cc, allowed.waf = true, true, true
        end
        keys(site, allowed)
        require('cdn.cc.schema').site(site)
        if site.waf ~= nil then require('cdn.waf.rules').validate_site(site.waf, value.waf_libraries or {}) end
        assert(id(site.id) and id(site.user_id) and id(site.user_package_id)
            and not ids[site.id], 'POLICY_ID_INVALID')
        ids[site.id] = true
        local limit = site.package_connection_limit
        if limit == nil then limit = 0 end
        local prior = package_limits[site.user_package_id]
        assert(type(limit) == 'number' and limit >= 0 and limit <= 4294967295 and limit % 1 == 0
            and (prior == nil or prior == limit), 'POLICY_PACKAGE_LIMIT_INVALID')
        package_limits[site.user_package_id] = limit
        assert(type(site.hosts) == 'table' and #site.hosts > 0
            and type(site.disable_reasons) == 'table', 'POLICY_SITE_INVALID')
        ports(site.http_ports)
        ports(site.https_ports)
        assert(#site.http_ports + #site.https_ports > 0, 'POLICY_PORTS_EMPTY')
        local all_ports = {}
        for _, values in ipairs({ site.http_ports, site.https_ports }) do
            for _, port in ipairs(values) do
                assert(not all_ports[port], 'POLICY_PORT_DUPLICATE')
                all_ports[port] = true
            end
        end
        local reasons = {}
        for _, reason in ipairs(site.disable_reasons) do
            assert(({ ADMIN_LOCK = true, PACKAGE_EXPIRED = true, TRAFFIC_EXHAUSTED = true,
                ARREARS = true, USER = true })[reason] and not reasons[reason], 'POLICY_REASON_INVALID')
            reasons[reason] = true
        end
        for _, host in ipairs(site.hosts) do
            assert(hostname(host), 'POLICY_HOST_INVALID')
            for _, protocol in ipairs({ 'http', 'https' }) do
                for _, port in ipairs(site[protocol .. '_ports']) do
                    local key = protocol .. ':' .. port .. ':' .. host
                    assert(not domains[key], 'POLICY_ROUTE_DUPLICATE')
                    domains[key] = true
                end
            end
        end
        local options = site.log_options or {}
        assert(type(options) == 'table', 'POLICY_LOG_INVALID')
        for key, v in pairs(options) do
            if key == 'request_body_limit_kib' then
                assert(type(v) == 'number' and v % 1 == 0 and v >= 1 and v <= 64, 'POLICY_LOG_LIMIT')
            else
                assert((key == 'request_headers' or key == 'response_headers' or key == 'request_body')
                    and type(v) == 'boolean', 'POLICY_LOG_INVALID')
            end
        end
    end
    ids = {}
    for _, stream in ipairs(value.streams) do
        local allowed = { id = true, user_id = true, user_package_id = true, listens = true, disabled = true }
        if value.schema_version == 2 then
            -- M6-09: Nginx renders these; the Go signer validates them fully.
            allowed.origins, allowed.balance, allowed.proxy_protocol = true, true, true
            allowed.conn_limit_per_ip, allowed.acl = true, true
        end
        keys(stream, allowed)
        assert(id(stream.id) and id(stream.user_id) and id(stream.user_package_id)
            and not ids[stream.id] and type(stream.disabled) == 'boolean', 'POLICY_STREAM_INVALID')
        ids[stream.id] = true
        assert(type(stream.listens) == 'table' and #stream.listens > 0, 'POLICY_LISTENS_INVALID')
        for _, listen in ipairs(stream.listens) do
            keys(listen, { port = true, protocol = true })
            ports({ listen.port })
            assert(listen.protocol == 'TCP' or listen.protocol == 'UDP', 'POLICY_PROTOCOL_INVALID')
            local key = listen.protocol .. ':' .. listen.port
            assert(not listens[key], 'POLICY_LISTEN_DUPLICATE')
            listens[key] = true
        end
    end
    if value.schema_version == 2 then require('cdn.l2_schema').validate(value, id, hostname) end
    return value
end
function M.load(path, version, digest, page)
    local file = assert(io.open(path, 'rb'))
    local raw = assert(file:read('*a'))
    assert(file:close())
    local value = M.validate(assert(json.decode(raw)))
    if value.schema_version == 2 then
        require('cdn.l2').configure(value, assert(path:match('^(.*)/[^/]+$')) .. '/l2-runtime.json', version, digest)
    end
    local directory = assert(page:match('^(.*)/[^/]+$'))
    local pages = require('cdn.error_page').load(directory, value.error_pages)
    local current = assert(json.encode({ version = version, digest = digest, config = value }))
    local name = ngx.config.subsystem == 'stream' and 'cdn_stream_policy' or 'cdn_policy'
    assert(ngx.shared[name]:safe_set('current_json', current))
    M.value, M.version, M.digest, M.pages, M.page = value, version, digest, pages, pages.domain_not_configured
end
return M
