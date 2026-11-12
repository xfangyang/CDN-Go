-- R-PKG-11: requests in different workers and generations share the package key.
local limit = require('cdn.package_limit')

describe('R-PKG-11 HTTP package connections', function()
    local previous, ngx, dict, errors
    before_each(function()
        previous, errors = _G.ngx, {}
        dict = { values = {} }
        function dict:get(key) return self.values[key] end
        function dict:incr(key, delta)
            if self.values[key] == nil then return nil, 'not found' end
            self.values[key] = self.values[key] + delta
            return self.values[key]
        end
        function dict:safe_add(key, count)
            if self.values[key] ~= nil then return nil, 'exists' end
            if self.full then return nil, 'no memory' end
            self.values[key] = count
            return true
        end
        ngx = { var = {}, shared = { cdn_conn = dict }, ERR = 1,
            log = function(_, _, message) errors[#errors + 1] = message end }
        _G.ngx = ngx
    end)
    after_each(function() _G.ngx = previous end)

    it('counts an unlimited old generation and frees the reservation exactly once', function()
        local package_id = '9007199254740993'
        assert.is_true(limit.enter({ id = '1', user_package_id = package_id }))
        local old = ngx.var
        ngx.var = {}
        assert.is_false(limit.enter({ id = '2', user_package_id = package_id, package_connection_limit = 1 }))
        limit.leave() -- A refused request owns no reservation.
        ngx.var = {}
        assert.is_true(limit.enter({ id = '3', user_package_id = '9007199254740992', package_connection_limit = 1 }))
        limit.leave()
        assert.equal(1, dict.values['package:' .. package_id])
        ngx.var = old
        limit.leave()
        limit.leave()
        assert.equal(0, dict.values['package:' .. package_id])
        assert.is_true(limit.enter({ id = '2', user_package_id = package_id, package_connection_limit = 1 }))
        assert.same({}, errors)
    end)

    it('reserves a request once when an internal redirect repeats access', function()
        local site = { user_package_id = '1', package_connection_limit = 1 }
        assert.is_true(limit.enter(site))
        ngx.ctx = {} -- nginx clears the Lua request context on internal redirects.
        assert.is_true(limit.enter(site))
        assert.equal(1, dict.values['package:1'])
        limit.leave()
        assert.equal(0, dict.values['package:1'])
    end)

    it('undoes a losing admission when another worker reaches the limit', function()
        local site = { user_package_id = '1', package_connection_limit = 2 }
        assert.is_true(limit.enter(site))
        ngx.var = {}
        local increment = dict.incr
        function dict:incr(key, delta)
            self.incr = increment
            assert.equal(2, self:incr(key, 1)) -- Another admission after our precheck.
            return increment(self, key, delta)
        end
        assert.is_false(limit.enter(site))
        limit.leave()
        assert.equal(2, dict.values['package:1'])
    end)

    it('preserves live counters on capacity failure and keeps unlimited service available', function()
        assert.is_true(limit.enter({ user_package_id = '1', package_connection_limit = 1 }))
        local live = ngx.var
        ngx.var, dict.full = {}, true
        assert.is_false(limit.enter({ user_package_id = '2', package_connection_limit = 1 }))
        assert.is_true(limit.enter({ user_package_id = '2', package_connection_limit = 0 }))
        limit.leave()
        assert.equal(1, dict.values['package:1'])
        assert.is_nil(dict.values['package:2'])
        assert.same({ 'no memory', 'no memory' }, errors)
        ngx.var = live
        limit.leave()
        assert.equal(0, dict.values['package:1'])
    end)
end)
