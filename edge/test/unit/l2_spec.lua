require('test.unit.lua_json')
local cache = require('cdn.cache')
local select = require('cdn.l2_select')
local json = require('cjson.safe')
local l2 = require('cdn.l2')

local function request()
    return { method = 'GET', scheme = 'http', host = 'example.test.invalid', port = 80,
        uri = '/assets/file.css', raw_uri = '/assets/file.css?b=2&a=1', ip = '192.0.2.1',
        args = {}, variables = {} }
end
local function rule(scope, value)
    return { scope = scope, value = value, ttl_seconds = 42, ignore_query = false, bypass = {} }
end
local function regex(value, pattern)
    local from = value:find(pattern)
    return from
end

describe('M4-06/U-065 shared cache request qualification', function()
    it('accepts only GET/HEAD and the first matching rule', function()
        local value = request()
        local rules = { rules = { rule('DIRECTORY', '/assets/'), rule('ALL', '') } }
        assert.equal(1, cache.decide(rules, value, regex).index)
        value.method = 'HEAD'
        assert.equal(1, cache.decide(rules, value, regex).index)
        value.method = 'POST'
        assert.is_nil(cache.decide(rules, value, regex))
        value.method, value.uri = 'GET', '/assetsonly'
        assert.equal(2, cache.decide(rules, value, regex).index)
    end)
    it('never resumes later cache rules after a request bypass', function()
        local first, value = rule('ALL', ''), request()
        first.bypass = { { field = 'ARG', name = 'skip', pattern = '^yes$' } }
        local policy = { rules = { first, rule('ALL', '') } }
        assert.equal(1, cache.decide(policy, value, regex).index)
        value.args.skip = { 'no', 'yes' }
        assert.is_nil(cache.decide(policy, value, regex))
        value.args.skip = 'no'
        assert.equal(1, cache.decide(policy, value, regex).index)
    end)
    it('handles every bypass field and does not match a missing argument', function()
        local value = request()
        for _, item in ipairs({ { 'REQUEST_URI', '', 'b=2' }, { 'URI', '', 'file.css' },
            { 'IP', '', '192.0.2.1' }, { 'PROTOCOL', '', '^http$' },
            { 'HOST', '', 'example.test.invalid' }, { 'VARIABLE', 'http_cookie', '^skip$' } }) do
            local first = rule('ALL', '')
            first.bypass = { { field = item[1], name = item[2], pattern = item[3] } }
            value.variables.http_cookie = 'skip'
            assert.is_nil(cache.decide({ rules = { first } }, value, regex))
        end
        local first = rule('ALL', '')
        first.bypass = { { field = 'ARG', name = 'missing', pattern = '^$' } }
        assert.is_not_nil(cache.decide({ rules = { first } }, value, regex))
        value.args.missing = true
        assert.is_nil(cache.decide({ rules = { first } }, value, regex))
        first.bypass[1].pattern = 'x$'
        value.args.missing = 'x\n'
        assert.is_not_nil(cache.decide({ rules = { first } }, value, regex))
    end)
    it('matches home/path/suffix and isolates native cache keys by site/rule/entry', function()
        local value = request()
        for _, item in ipairs({ { 'HOME', '', '/' }, { 'PATH', '/exact', '/exact' },
            { 'SUFFIX', '.css', '/assets/file.css' } }) do
            value.uri = item[3]
            assert.equal(1, cache.decide({ rules = { rule(item[1], item[2]) } }, value, regex).index)
        end
        local first = rule('ALL', '')
        first.ignore_query = true
        local decision = cache.decide({ rules = { first } }, value, regex)
        local a = cache.key('1', decision, value)
        value.raw_uri = '/assets/file.css?different=yes'
        assert.equal(a, cache.key('1', decision, value))
        assert.is_not_equal(a, cache.key('2', decision, value))
        value.port = 8080
        assert.is_not_equal(a, cache.key('1', decision, value))
    end)
end)

describe('M4-06/U-065 weighted routing, hop and real identity', function()
    local pool = { { node_id = '9007199254740993', weight = 5 },
        { node_id = '10', weight = 2 }, { node_id = '2', weight = 1 } }
    it('uses numeric ID order and shared zero-based weighted round robin', function()
        local result = {}
        for counter = 0, 7 do result[#result + 1] = select.weighted(pool, counter).node_id end
        assert.same({ '2', '10', '10', '9007199254740993', '9007199254740993',
            '9007199254740993', '9007199254740993', '9007199254740993' }, result)
        assert.equal('2', select.weighted(pool, 8).node_id)
        assert.is_nil(select.weighted({}, 0))
    end)
    it('preserves raw URL vectors, exact 52-bit hashes and weights across workers', function()
        local vectors = {
            { 'http', 8080, '/a%2Fb?b=2&a=1', '4:http20:example.test.invalid4:808014:/a%2Fb?b=2&a=1',
                'c02e6fe895464', '9007199254740993' },
            { 'https', 443, '/a%2fb?a=1&b=2', '5:https20:example.test.invalid3:44314:/a%2fb?a=1&b=2',
                'e944b28f3025a', '10' },
            { 'http', 80, '/', '4:http20:example.test.invalid2:801:/', 'be38bead933a3', '9007199254740993' },
        }
        for _, v in ipairs(vectors) do
            local key = select.url_identity(v[1], 'example.test.invalid', v[2], v[3])
            assert.equal(v[4], key)
            assert.equal(v[6], select.hash(pool, key, v[5]).node_id)
        end
    end)
    it('separates entry TLS/port/Host from the final origin and never uses the probe port', function()
        local value = request()
        value.scheme, value.port = 'https', 8443
        value.raw_host, value.sni = 'Example.test.invalid:8443', 'example.test.invalid'
        local hop = select.hop({ id = '2', main_ip = '192.0.2.22', probe_port = 39999 }, value)
        assert.same({ scheme = 'https', port = 8443, host = 'Example.test.invalid:8443',
            sni = 'example.test.invalid', target = '192.0.2.22:8443', node_id = '2' }, hop)
        local site = { id = '5', origin = { protocol = 'HTTP', http_port = 8088, https_port = 9443,
            host_mode = 'FIXED', fixed_host = 'origin.test.invalid:8088' } }
        assert.same({ scheme = 'http', port = 8088, host = 'origin.test.invalid:8088',
            sni = 'origin.test.invalid', target = 'cdn_origin_5_8088' }, select.origin(site, value))
        site.origin.protocol, site.origin.host_mode = 'FOLLOW_SCHEME_PORT', 'REQUEST_HOST_PORT'
        assert.equal('https', select.origin(site, value).scheme)
        assert.equal(8443, select.origin(site, value).port)
    end)
    it('binds a unique node ID to authoritative main/additional IPs only', function()
        local peers = { { id = '7', ips = { '192.0.2.7', '192.0.2.17' } }, { id = '8', ips = { '192.0.2.8' } } }
        assert.is_true(select.authorized(peers, '192.0.2.17', '7'))
        assert.is_false(select.authorized(peers, '192.0.2.8', '7'))
        assert.is_false(select.authorized(peers, '192.0.2.99', '7'))
        assert.is_false(select.authorized(peers, '192.0.2.7', { '7', '8' }))
        assert.is_false(select.authorized(peers, '192.0.2.7', '07'))
        assert.equal('192.0.2.7', select.canonical_ip('192.0.2.7'))
        assert.equal('2001:db8::7', select.canonical_ip('2001:db8::7'))
        assert.is_nil(select.canonical_ip('192.000.2.7'))
        assert.is_nil(select.canonical_ip('2001:DB8:0:0::7'))
        assert.is_nil(select.canonical_ip({ '192.0.2.7', '192.0.2.8' }))
    end)
    it('rebuilds current-hop headers and drops old L2 paths on an L1 native HIT', function()
        local status, via = select.headers('L1', '7', 'MISS', '8', 'HIT from L2:8')
        assert.equal('HIT from L2:8, MISS from L1:7', status)
        assert.equal('L1:7, L2:8', via)
        status, via = select.headers('L1', '7', 'HIT', '8', 'HIT from L2:8')
        assert.equal('HIT from L1:7', status)
        assert.equal('L1:7', via)
        status, via = select.headers('L1', '7', 'BYPASS', nil, 'HIT from L2:999')
        assert.equal('MISS from L1:7', status)
        assert.equal('L1:7', via)
        assert.equal('MISS from L2:8', select.headers('L2', '8', nil, nil, 'HIT from L2:999'))
    end)
end)

describe('R-L2-01 three failures / three successes, no secondary pool fallback', function()
    it('treats unknown health as unavailable and changes state only at three consecutive observations', function()
        local state
        for n = 1, 3 do state = select.observe(state, true); assert.equal(n == 3, state.available) end
        state = select.observe(state, false)
        assert.is_true(state.available)
        state = select.observe(state, true)
        assert.equal(0, state.failures)
        for n = 1, 3 do state = select.observe(state, false); assert.equal(n < 3, state.available) end
        for n = 1, 3 do state = select.observe(state, true); assert.equal(n == 3, state.available) end
    end)
    it('filters only the preselected pool and rejects unknown derived fields', function()
        local runtime = { schema_version = 1, node_id = '7', nodes = {
            { id = '8', main_ip = '192.0.2.8', probe_port = 80, available = true },
            { id = '9', main_ip = '192.0.2.9', probe_port = 80, available = true } }, configs = {
            { id = '1', mode = 'GLOBAL', load_method = 'ROUND_ROBIN',
                candidates = { { node_id = '8', weight = 1 } } } } }
        local nodes, configs = l2.validate(runtime, '7')
        l2.nodes, l2.configs = nodes, configs
        local dict = { values = {} }
        function dict:get(key) return self.values[key] end
        function dict:safe_set(key, value) self.values[key] = value; return true end
        for _ = 1, 3 do l2.record(dict, nodes['9'], true) end
        assert.equal(0, #l2.pool(configs['1'], dict))
        for _ = 1, 3 do l2.record(dict, nodes['8'], true) end
        assert.equal('8', l2.pool(configs['1'], dict)[1].node_id)
        nodes['8'].available = false
        assert.equal(0, #l2.pool(configs['1'], dict))
        runtime.configs[1].fallback = '9'
        assert.has_error(function() l2.validate(runtime, '7') end)
        assert.is_string(json.encode(runtime))
    end)
end)
