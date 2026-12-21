-- M7-07 real-machine fix: cjson encodes an empty Lua table as `{}`, and the Agent reads `bans` and
-- `crawlers` as lists. An empty answer must therefore carry cjson's empty-array metatable.
describe('M7-07 firewall control empty lists', function()
    local rpc, marker

    setup(function()
        marker = {}
        package.loaded['cjson.safe'] = nil
        package.preload['cjson.safe'] = function()
            return {
                empty_array_mt = marker,
                encode = function() return '' end,
                decode = function(raw)
                    if raw == '{"operation":"drain_bans"}' then return { operation = 'drain_bans' } end
                    if raw == '{"operation":"drain_crawlers"}' then return { operation = 'drain_crawlers' } end
                    return nil, 'unexpected'
                end,
            }
        end
        package.loaded['cdn.firewall_rpc'] = nil
        package.loaded['cdn.cc.firewall'] = { drain = function() return {} end }
        package.loaded['cdn.cc.crawler'] = { drain = function() return {} end }
        rpc = require('cdn.firewall_rpc')
    end)

    teardown(function()
        package.preload['cjson.safe'] = nil
        package.loaded['cjson.safe'] = nil
        package.loaded['cdn.firewall_rpc'] = nil
        package.loaded['cdn.cc.firewall'] = nil
        package.loaded['cdn.cc.crawler'] = nil
    end)

    it('marks an empty ban list and an empty crawler list as JSON arrays', function()
        assert.are.equal(marker, getmetatable(rpc.execute('{"operation":"drain_bans"}', {}).bans))
        assert.are.equal(marker, getmetatable(rpc.execute('{"operation":"drain_crawlers"}', {}).crawlers))
    end)
end)
