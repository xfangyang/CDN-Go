-- R-L2-01/U-065: only the pre-resolved condition pool is filtered by local health.
local json = require('cjson.safe')
local select = require('cdn.l2_select')
local M = {}
local interval, timeout = 10, 1000

local function keys(value, allowed)
    assert(type(value) == 'table', 'L2_RUNTIME_INVALID')
    for key in pairs(value) do assert(allowed[key], 'L2_RUNTIME_FIELD_UNKNOWN') end
end
local function id(value)
    return type(value) == 'string' and value:match('^[1-9]%d*$')
        and (#value < 19 or #value == 19 and value <= '9223372036854775807')
end
local function port(value) return type(value) == 'number' and value % 1 == 0 and value > 0 and value < 65536 end
local function address(value)
    if type(value) ~= 'string' or value:find('..', 1, true)
        or value:sub(1, 1) == '.' or value:sub(-1) == '.' then return false end
    local count = 0
    for part in value:gmatch('[^.]+') do
        if not part:match('^%d+$') or tonumber(part) > 255 or tostring(tonumber(part)) ~= part then return false end
        count = count + 1
    end
    return count == 4
end
function M.validate(value, node_id)
    keys(value, { schema_version = true, node_id = true, configs = true, nodes = true })
    assert(value.schema_version == 1 and value.node_id == node_id
        and type(value.configs) == 'table' and type(value.nodes) == 'table', 'L2_RUNTIME_INVALID')
    local nodes, configs = {}, {}
    for _, node in ipairs(value.nodes) do
        keys(node, { id = true, main_ip = true, probe_port = true, available = true })
        assert(id(node.id) and not nodes[node.id] and address(node.main_ip) and port(node.probe_port)
            and type(node.available) == 'boolean', 'L2_RUNTIME_NODE_INVALID')
        nodes[node.id] = node
    end
    for _, config in ipairs(value.configs) do
        keys(config, { id = true, mode = true, load_method = true, candidates = true })
        assert(id(config.id) and not configs[config.id] and (config.mode == 'GLOBAL' or config.mode == 'CACHE_ONLY')
            and (config.load_method == 'ROUND_ROBIN' or config.load_method == 'URL_HASH')
            and type(config.candidates) == 'table', 'L2_RUNTIME_CONFIG_INVALID')
        local seen = {}
        for _, candidate in ipairs(config.candidates) do
            keys(candidate, { node_id = true, weight = true })
            assert(nodes[candidate.node_id] and not seen[candidate.node_id] and type(candidate.weight) == 'number'
                and candidate.weight % 1 == 0 and candidate.weight > 0 and candidate.weight <= 100,
                'L2_RUNTIME_CANDIDATE_INVALID')
            seen[candidate.node_id] = true
        end
        configs[config.id] = config
    end
    return nodes, configs
end

function M.configure(value, path, version, digest)
    if value.schema_version ~= 2 then M.nodes, M.configs = nil, nil; return end
    local file = assert(io.open(path, 'rb'))
    local raw = assert(file:read('*a'))
    assert(file:close())
    M.nodes, M.configs = M.validate(assert(json.decode(raw)), value.node.id)
    assert(value.node.type == 'L1' or next(M.configs) == nil, 'L2_RECURSIVE_ROUTING')
    M.token = version .. ':' .. digest
end

local function state_key(node) return 'health:' .. node.id .. ':' .. node.main_ip .. ':' .. node.probe_port end
function M.health(dict, node)
    local raw = dict:get(state_key(node))
    if not raw then return nil end
    return assert(json.decode(raw))
end
function M.record(dict, node, success)
    local value = select.observe(M.health(dict, node), success)
    assert(dict:safe_set(state_key(node), assert(json.encode(value))))
    return value
end

function M.pool(config, dict)
    local out = {}
    for _, candidate in ipairs(config.candidates) do
        local node = M.nodes[candidate.node_id]
        local health = M.health(dict, node)
        if node.available and health and health.available then out[#out + 1] = candidate end
    end
    return out
end
function M.choose(config_id, request, prepared_pool)
    local config = assert(M.configs[config_id], 'L2_CONFIG_MISSING')
    local dict = ngx.shared.cdn_l2
    local pool = prepared_pool or M.pool(config, dict)
    if #pool == 0 then return nil end
    local candidate
    if config.load_method == 'URL_HASH' then
        candidate = select.hash(pool, select.url_identity(request.scheme, request.host, request.port, request.raw_uri))
    else
        local counter = assert(dict:incr('rr:' .. config_id, 1, 0))
        candidate = select.weighted(pool, counter - 1)
    end
    return M.nodes[candidate.node_id]
end

local function probe(node)
    local socket = ngx.socket.tcp()
    socket:settimeout(timeout)
    local ok = socket:connect(node.main_ip, node.probe_port)
    if ok then
        local closed, err = socket:close()
        if not closed then ngx.log(ngx.WARN, 'L2_PROBE_CLOSE_FAILED: ', err) end
    end
    M.record(ngx.shared.cdn_l2, node, ok ~= nil and ok ~= false)
end
local function tick(premature)
    if premature or ngx.worker.exiting() or ngx.shared.cdn_l2:get('generation') ~= M.token then return end
    local threads = {}
    for _, node in pairs(M.nodes) do threads[#threads + 1] = ngx.thread.spawn(probe, node) end
    for _, thread in ipairs(threads) do
        local ok, err = ngx.thread.wait(thread)
        if not ok then ngx.log(ngx.ERR, 'L2_PROBE_FAILED: ', err) end
    end
end
function M.start()
    if ngx.config.subsystem ~= 'http' or not M.nodes or ngx.worker.id() ~= 0 then return end
    assert(ngx.shared.cdn_l2:safe_set('generation', M.token))
    assert(ngx.timer.at(0, tick))
    assert(ngx.timer.every(interval, tick))
end
return M
