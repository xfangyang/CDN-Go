require('test.unit.lua_json')
local monitor = require('cdn.package_monitor')

describe('U-082 package telemetry evidence', function()
    local previous, state, connections, counter
    local function dictionary(values)
        local d = { values = values or {} }
        function d:get(k) return self.values[k] end
        function d:safe_add(k, v)
            if self.values[k] ~= nil then return nil, 'exists' end
            if self.full then return nil, 'no memory' end
            self.values[k] = v
            return true
        end
        function d:safe_set(k, v) self.values[k] = v; return true end
        function d:incr(k, v)
            if self.values[k] == nil then return nil, 'not found' end
            self.values[k] = self.values[k] + v
            return self.values[k]
        end
        return d
    end
    before_each(function()
        previous = _G.ngx
        _G.ngx = { ERR = 1, log = function() end }
        state = dictionary({ ['package-monitor:epoch'] = 1, ['package-monitor:loss'] = 0,
            ['package-monitor:untracked'] = 0, ['package-monitor:invalid'] = 0, incoming = 0 })
        connections = dictionary()
        counter = monitor.new(state, connections, 1, { '1', '2' }, '7', 'TEST ONLY digest')
    end)
    after_each(function() _G.ngx = previous end)

    it('reports explicit zero only after a whole healthy minute and retains the sealed totals', function()
        counter:observe(119, true)
        for second = 120, 179 do counter:observe(second, true) end
        counter:record(120, '1', 1234)
        assert.same({}, counter:receipt(179, {}, true).traffic_minutes)
        state.values['writers:120'] = 1
        counter:observe(180, true)
        assert.same({}, counter:receipt(180, {}, true).traffic_minutes)
        state.values['writers:120'] = 0
        counter:observe(181, true)
        state.values['package-monitor:bytes:1:120:1'] = nil -- Retained receipt does not depend on live keys.
        local receipt = counter:receipt(182, { ['1'] = 3 }, true)
        assert.same({ { user_package_id = '1', connections = '3' }, { user_package_id = '2', connections = '0' } },
            receipt.connections)
        assert.same({ { minute = 120, packages = {
            { user_package_id = '1', bytes_out = '1234' }, { user_package_id = '2', bytes_out = '0' } } } },
            receipt.traffic_minutes)
        assert.same({}, counter:receipt(300.01, {}, true).traffic_minutes)
    end)

    it('omits incomplete, previous-generation, and untracked activity evidence', function()
        counter:untracked(1)
        assert.is_nil(counter:receipt(179, {}, true).connections)
        counter:untracked(-1)
        assert.equal('0', counter:receipt(179, {}, true).connections[1].connections)
        counter:observe(119, true)
        for second = 120, 179 do counter:observe(second, true) end
        state.full = true
        counter:record(120, '1', 12)
        state.full = false
        counter:observe(180, true)
        assert.same({}, counter:receipt(180, {}, true).traffic_minutes)
        state.values['package-monitor:epoch'] = 2
        assert.is_nil(counter:receipt(181, {}, true))
    end)

    it('distinguishes draining workers from uninstrumented processes and cache helpers', function()
        connections.values[monitor.worker_key(10)] = '1:1'
        connections.values[monitor.worker_key(11)] = '1:2'
        connections.values[monitor.worker_key(12)] = '0:1'
        local alive = function(pid) return pid ~= 16 end
        local helper = function(pid) return pid == 13 end
        local known, older = counter:workers({ 10, 11, 11, 12, 13, 16 }, 2, alive, helper)
        assert.is_true(known)
        assert.is_true(older)
        known = counter:workers({ 10, 11, 14 }, 2, alive, helper)
        assert.is_false(known)
        known = counter:workers({ 10, 13, 13, 13 }, 1, alive, helper)
        assert.is_false(known) -- The pinned worker PID list may have truncated.
    end)
end)
