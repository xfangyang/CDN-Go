-- M7-04: the local control the Agent uses for the kernel ban set.
require('test.unit.lua_json')
local firewall = require('cdn.cc.firewall')
local rpc = require('cdn.firewall_rpc')
local json = require('cjson.safe')

local function dict()
    local data = {}
    return {
        get = function(_, key) return data[key] end,
        set = function(_, key, value) data[key] = value; return true end,
        delete = function(_, key) data[key] = nil end,
        rpush = function(_, key, value)
            data[key] = data[key] or {}
            table.insert(data[key], value)
            return #data[key]
        end,
        lpop = function(_, key) return data[key] and table.remove(data[key], 1) end,
    }
end

describe('M7-04 firewall control', function()
    it('hands the queued bans to the Agent once', function()
        local d = dict()
        firewall.punish(d, { block_mode = 'IPSET' }, '7', '203.0.113.9', 600, 'r1', 100)
        local result = rpc.execute(json.encode({ operation = 'drain_bans', limit = 10 }), d)
        assert.are.equal(1, #result.bans)
        assert.are.equal('203.0.113.9', result.bans[1].network)
        assert.are.equal('r1', result.bans[1].rule)
        assert.are.equal('203.0.113.9', result.bans[1].ip)
        assert.is_true(result.bans[1].kernel)
        assert.are.equal(0, #rpc.execute(json.encode({ operation = 'drain_bans' }), d).bans)
    end)

    it('M7-07 a ban of a client without kernel set is reported with the address the client used', function()
        local d = dict()
        firewall.punish(d, nil, '7', '2001:db8:1:2:aaaa:bbbb:cccc:dddd', 600, nil, 100)
        local bans = rpc.execute(json.encode({ operation = 'drain_bans' }), d).bans
        assert.are.equal(1, #bans)
        assert.are.equal('2001:db8:1:2::/64', bans[1].network)
        assert.are.equal('2001:db8:1:2:aaaa:bbbb:cccc:dddd', bans[1].ip)
        assert.are.equal('-', bans[1].rule)
        assert.is_false(bans[1].kernel)
    end)

    it('R-CC-02 lifts one ban on request and refuses unknown input', function()
        local d = dict()
        firewall.ban(d, '7', '203.0.113.9', 60, 'r1')
        assert.is_true(rpc.execute(json.encode({ operation = 'unban', site = '7', ip = '203.0.113.9' }), d).unbanned)
        assert.is_nil(firewall.banned(d, '7', '203.0.113.9'))
        assert.is_not_nil(rpc.execute(json.encode({ operation = 'unban', site = '7' }), d).error)
        assert.is_not_nil(rpc.execute(json.encode({ operation = 'x' }), d).error)
        assert.is_not_nil(rpc.execute(json.encode({ operation = 'drain_bans', extra = 1 }), d).error)
        assert.is_not_nil(rpc.execute('not json', d).error)
    end)

    it('R-CC-08 passes the crawler questions to the Agent and records its answers', function()
        local d = dict()
        local crawler = require('cdn.cc.crawler')
        crawler.request(d, 'bing', '157.55.39.1')
        local result = rpc.execute(json.encode({ operation = 'drain_crawlers' }), d)
        assert.are.same({ { engine = 'bing', ip = '157.55.39.1' } }, result.crawlers)
        local answer = { operation = 'crawler_result', engine = 'bing', ip = '157.55.39.1', verified = true }
        assert.is_true(rpc.execute(json.encode(answer), d).recorded)
        assert.are.equal('verified', crawler.status(d, 'bing', '157.55.39.1'))
        answer.verified = false
        answer.ip = '203.0.113.9'
        rpc.execute(json.encode(answer), d)
        assert.are.equal('rejected', crawler.status(d, 'bing', '203.0.113.9'))
        assert.are.equal('unknown', crawler.status(d, 'google', '157.55.39.1'))
    end)

    it('R-CC-08 refuses answers for unknown engines, bad addresses and missing verdicts', function()
        local d = dict()
        for _, bad in ipairs({
            { engine = 'evil', ip = '203.0.113.9', verified = true },
            { engine = 'bing', ip = 'not-an-ip', verified = true },
            { engine = 'bing', ip = '203.0.113.9' },
        }) do
            bad.operation = 'crawler_result'
            assert.is_not_nil(rpc.execute(json.encode(bad), d).error)
        end
    end)
end)
