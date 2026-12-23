-- U-043 / R-PKG-08 / R-STREAM-04: deterministic clocks exercise the actual counter/snapshot algorithm.
require('test.unit.lua_json')
local metering = require('cdn.metering')
local function dictionary()
    local d = { data = {} }
    function d:get(k) return self.data[k] end
    function d:safe_add(k, v)
        if self.data[k] ~= nil then return nil, 'exists' end
        if self.full then return nil, 'no memory' end
        self.data[k] = v
        return true
    end
    function d:safe_set(k, v)
        if self.data[k] == nil and self.full then return nil, 'no memory' end
        self.data[k] = v
        return true
    end
    function d:replace(k, v)
        if self.data[k] == nil then return nil, 'not found' end
        self.data[k] = v
        return true
    end
    function d:incr(k, n)
        if self.data[k] == nil then return nil, 'not found' end
        self.data[k] = self.data[k] + n
        return self.data[k]
    end
    function d:delete(k) self.data[k] = nil end
    function d:get_keys()
        local keys = {}
        for k in pairs(self.data) do keys[#keys + 1] = k end
        table.sort(keys)
        return keys
    end
    return d
end
describe('M3-05 consistent completion-minute counters', function()
    local d, c, now, a, b
    before_each(function()
        d, c, now = dictionary(), dictionary(), 119.9
        local clock = function() return now end
        a = metering.new(d, c, clock, 10, function() return true end)
        b = metering.new(d, c, clock, 11, function() return true end)
    end)
    it('accumulates workers, leaves bytes distinct, and never clears on a new generation', function()
        assert.is_true(a:record('site', '9007199254740993',
            { requests = 1, body_bytes_out = 7, bytes_out = 100, status_5xx = 1 }))
        assert.is_true(b:record('site', '9007199254740993',
            { requests = 1, body_bytes_out = 0, bytes_out = 200, status_4xx = 1, blocked = 1 }))
        now = 120
        local rows = assert(a:snapshot(60))
        assert.equal(2, rows[1].requests)
        assert.equal(7, rows[1].body_bytes_out)
        assert.equal(300, rows[1].bytes_out)
        assert.equal(1, rows[1].blocked)
        assert.equal(1, rows[1].status_5xx)
        assert.same(rows, b:snapshot(60))
    end)
    it('assigns late completions to the new minute and keeps stream status/cache zero', function()
        assert.is_true(a:record('site', '1', { requests = 1 }))
        now = 120
        assert.is_true(a:record('stream', '1', { requests = 1, body_bytes_out = 9 }))
        assert.equal('site', assert(a:snapshot(60))[1].resource_type)
        assert.is_nil(a:snapshot(120))
        now = 180
        local row = assert(a:snapshot(120))[1]
        assert.equal('stream', row.resource_type)
        assert.equal(0, row.status_2xx)
        assert.equal(0, row.cache_hits)
    end)
    it('samples all workers once per second and does not sum overlapping sampler peaks', function()
        assert(a:enter('site', '1')); assert(b:enter('site', '1'))
        assert.is_true(a:sample()); assert.is_true(b:sample())
        assert.is_true(a:leave('site', '1'))
        assert.is_true(a:sample())
        now = 120
        assert.equal(2, assert(a:snapshot(60))[1].peak_connections)
    end)
    it('rejects in-flight readers and changed snapshots without destructive reads', function()
        assert.is_true(a:record('site', '1', { requests = 1 }))
        now = 120
        d.data.incoming = 1
        assert.is_nil(a:snapshot(60))
        d.data.incoming = 0
        local original = d.get_keys
        function d:get_keys(...) self.data['revision:60'] = self.data['revision:60'] + 1; return original(self, ...) end
        assert.is_nil(a:snapshot(60))
        d.get_keys = original
        assert.equal(1, assert(a:snapshot(60))[1].requests)
    end)
    it('fails explicitly on exhausted memory, invalid counters and underflow', function()
        d.full = true
        assert.is_nil(a:record('site', '1', { requests = 1 }))
        d.full = false
        assert.is_nil(a:record('site', '1', { requests = -1 }))
        assert.is_nil(a:record('site', '1', { bytes_out = 0.5 }))
        assert.is_nil(a:leave('site', '1'))
        assert.is_nil(a:snapshot(119))
    end)
    it('can snapshot an ended minute while another minute keeps changing', function()
        assert.is_true(a:record('site', '1', { requests = 1 }))
        now = 120
        local original = d.get_keys
        function d:get_keys(...)
            self.data['writers:120'] = 2
            self.data['revision:120'] = (self.data['revision:120'] or 0) + 1
            return original(self, ...)
        end
        assert.equal(1, assert(a:snapshot(60))[1].requests)
    end)
    it('marks an incomplete bucket unreadable instead of silently treating missing data as zero', function()
        assert.is_true(a:record('site', '1', { requests = 1 }))
        d.data['bytes_out:60:site:1'] = 9007199254740991
        assert.is_nil(a:record('site', '1', { bytes_out = 2 }))
        now = 120
        assert.is_nil(a:snapshot(60))
    end)
    it('removes dead worker counts instead of carrying stale activity forever', function()
        assert(a:enter('site', '1'))
        b.alive = function() return false end
        assert.is_true(b:sample())
        assert.is_nil(c:get('site:1:10'))
    end)
    it('M3-06 seals a final minute, rejects stale releases, and purges every counter', function()
        assert.is_true(a:record('site', '1', { requests = 1, bytes_out = 10, status_2xx = 1 }))
        now = 120
        assert.same({60}, a:minutes())
        assert.is_true(a:seal(60))
        local rows, err, revision = a:snapshot(60)
        assert.is_nil(err)
        assert.equal(1, rows[1].requests)
        assert.is_nil(a:release(60, revision + 1))
        assert.equal(1, assert(a:snapshot(60))[1].requests)
        assert.is_true(a:release(60, revision))
        assert.same({}, a:minutes())
        assert.is_nil(d:get('status_2xx:60:site:1'))
        assert.is_true(a:release(60, revision)) -- lost release response
        now = 119.9
        assert.is_nil(a:record('site', '1', { requests = 1 })) -- clock rollback
    end)
    it('M3-06 resumes a partial purge without presenting its remaining keys as a fresh snapshot', function()
        assert.is_true(a:record('site', '1', { requests = 1, bytes_out = 10 }))
        now = 120
        local _, _, revision = a:snapshot(60)
        d.data['release:60'] = revision
        d:delete('requests:60:site:1')
        assert.is_nil(a:snapshot(60))
        assert.is_true(a:release(60, revision))
        assert.same({}, a:minutes())
    end)
    it('U-044 expires invalid buckets using an explicit incomplete alarm summary', function()
        assert.is_true(a:record('site', '1', { requests = 1, bytes_out = 10 }))
        d.data['bucket:60:site:1'] = 1
        now = 120 + 86400 - 1
        assert.is_nil(a:expiry_summary(60))
        now = 120 + 86400
        local summary, err, revision = a:expiry_summary(60)
        assert.is_nil(err)
        assert.equal(1, summary.rows)
        assert.is_true(summary.incomplete)
        assert.equal('unknown', summary.bytes_out)
        assert.is_true(a:release(60, revision))
        assert.same({}, a:minutes())
    end)
end)

describe('R-PKG-08 second layer transfer is not billed', function()
    it('counts visitor bytes on the entry node only and keeps the raw counters', function()
        local previous, instance, seen = _G.ngx, metering.instance, nil
        _G.ngx = { config = { subsystem = 'http' }, ctx = {}, var = {} }
        local proxy = require('cdn.proxy')
        metering.instance = function()
            return { record = function(_, _, _, values) seen = values; return true end }
        end
        for _, case in ipairs({ { type = 'L1', billed = 10 }, { type = 'L2', billed = 0 } }) do
            _G.ngx = { config = { subsystem = 'http' }, ctx = {}, var = { body_bytes_sent = '10',
                bytes_sent = '20', request_length = '5', status = '200', cdn_metering_resource = '1:2',
                cdn_metering_reservation = '' } }
            proxy.account({ type = case.type })
            metering.log()
            assert.equal(case.billed, seen.body_bytes_out, case.type)
            assert.equal(20, seen.bytes_out, case.type)
        end
        _G.ngx, metering.instance = previous, instance
    end)
end)
