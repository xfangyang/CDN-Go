-- U-043 / R-PKG-08 / R-STREAM-04: non-evicting counters; completion-minute billing.
local M = {}
local package_monitor = require('cdn.package_monitor')
local MAX = 9007199254740991 -- Lua numbers must remain exact integers.
local fields = { 'requests', 'body_bytes_out', 'bytes_out', 'bytes_in', 'origin_bytes', 'cache_hits',
    'status_2xx', 'status_3xx', 'status_4xx', 'status_5xx', 'blocked' }
local function integer(n) return type(n) == 'number' and n >= 0 and n <= MAX and n % 1 == 0 end
local function ensure(dict, key)
    local ok, err = dict:safe_add(key, 0)
    return ok or err == 'exists', err
end
local function add(dict, key, value)
    local ok, err = ensure(dict, key)
    if not ok then return nil, err end
    local n
    n, err = dict:incr(key, value)
    if not n or not integer(n) then return nil, err or 'counter overflow' end
    return n
end
function M.new(dict, connections, clock, pid, alive, monitor)
    local counter = { dict = dict, connections = connections, clock = clock, pid = tostring(pid), alive = alive,
        monitor = monitor }
    function counter:begin()
        local incoming, err = add(self.dict, 'incoming', 1)
        if not incoming then
            if self.monitor then self.monitor:invalidate() end
            return nil, err
        end
        -- The short global barrier covers clock assignment only; updates are isolated by minute.
        local minute = math.floor(self.clock() / 60) * 60
        if minute <= (self.dict:get('sealed_through') or 0) then
            if self.monitor then self.monitor:invalidate() end
            local left, leave_err = self.dict:incr('incoming', -1)
            if not left then return nil, leave_err end
            return nil, 'clock entered sealed minute'
        end
        local ok, reason = ensure(self.dict, 'revision:' .. minute)
        local writer
        if ok then writer, reason = add(self.dict, 'writers:' .. minute, 1) end
        if not writer and self.monitor then self.monitor:invalidate() end
        local left, leave_err = self.dict:incr('incoming', -1)
        if not writer or not left then return nil, reason or leave_err end
        return minute
    end
    function counter:finish(minute)
        local n, err = self.dict:incr('revision:' .. minute, 1)
        local left, leave_err = self.dict:incr('writers:' .. minute, -1)
        if not n or not left then return nil, err or leave_err end
        return true
    end
    function counter:bucket(kind, id, minute)
        local key = minute .. ':' .. kind .. ':' .. id
        local ok, err = ensure(self.dict, 'bucket:' .. key)
        if not ok then return nil, err end
        for _, field in ipairs(fields) do
            ok, err = ensure(self.dict, field .. ':' .. key)
            if not ok then return nil, err end
        end
        return key
    end
    function counter:record(kind, id, values, package_id)
        for _, field in ipairs(fields) do
            if not integer(values[field] or 0) then
                if self.monitor then self.monitor:invalidate() end
                return nil, 'invalid counter'
            end
        end
        local minute, err = self:begin()
        if not minute then return nil, err end
        -- Enter the global writer barrier BEFORE taking the completion timestamp.
        -- A reader after the minute ends can therefore detect every earlier writer.
        local key
        key, err = self:bucket(kind, id, minute)
        if key then
            for _, field in ipairs(fields) do
                local n
                n, err = self.dict:incr(field .. ':' .. key, values[field] or 0)
                if not n or not integer(n) then err = err or 'counter overflow'; break end
            end
        end
        if err then
            local marked, mark_err = self.dict:replace('bucket:' .. minute .. ':' .. kind .. ':' .. id, 1)
            if not marked then err = err .. '; invalid marker: ' .. tostring(mark_err) end
        end
        if self.monitor then
            if err or not package_id then self.monitor:invalidate()
            else self.monitor:record(minute, package_id, values.bytes_out or 0) end
        end
        local finished, finish_err = self:finish(minute)
        if not finished and self.monitor then self.monitor:invalidate() end
        if err or not finished then return nil, err or finish_err end
        return true
    end
    function counter:connection_key(kind, id, package_id)
        local key = kind .. ':' .. id .. ':' .. self.pid
        if self.monitor and self.monitor.worker_tag and package_id then
            key = key .. ':' .. package_id .. ':' .. self.monitor.worker_tag
        end
        return key
    end
    function counter:enter(kind, id, package_id)
        return add(self.connections, self:connection_key(kind, id, package_id), 1)
    end
    function counter:leave(kind, id, package_id)
        local key = self:connection_key(kind, id, package_id)
        local n, err = self.connections:incr(key, -1)
        if not n or n < 0 then return nil, err or 'negative active count' end
        return true
    end
    function counter:active()
        local counts, packages, known = {}, {}, true
        for _, key in ipairs(self.connections:get_keys(0)) do
            local kind, id, owner, package_id, tag = key:match('^(%a+):(%d+):(%d+):(%d+):(%d+:%d+)$')
            if not kind then kind, id, owner = key:match('^(%a+):(%d+):(%d+)$') end
            if kind then
                local n = self.connections:get(key) or 0
                local registered = tag and self.connections:get(package_monitor.worker_key(owner))
                if not self.alive(tonumber(owner)) or registered and tag ~= registered then
                    if self.monitor and n ~= 0 then self.monitor:invalidate() end
                    self.connections:delete(key)
                elseif integer(n) then
                    if n > 0 then
                        local resource = kind .. ':' .. id
                        counts[resource] = (counts[resource] or 0) + n
                        if package_id and registered then packages[package_id] = (packages[package_id] or 0) + n
                        else known = false end
                    end
                else
                    known = false
                end
            else
                local worker = key:match('^package%-monitor:worker:(%d+)$')
                if worker and not self.alive(tonumber(worker)) then self.connections:delete(key) end
            end
        end
        return counts, packages, known
    end
    function counter:sample()
        local minute, err = self:begin()
        if not minute then return nil, err end
        local counts, _, known = self:active()
        local ok
        for resource, n in pairs(counts) do
            if n > 0 then
                local kind, id = resource:match('^(%a+):(%d+)$')
                local key
                key, err = self:bucket(kind, id, minute)
                if not key then break end
                local peak_key = 'peak:' .. key .. ':' .. self.pid
                if n > (self.dict:get(peak_key) or 0) then
                    ok, err = self.dict:safe_set(peak_key, n)
                    if not ok then
                        local marked, reason = self.dict:replace('bucket:' .. key, 1)
                        if not marked then err = err .. '; invalid marker: ' .. tostring(reason) end
                        break
                    end
                end
            end
        end
        local finished, finish_err = self:finish(minute)
        if err or not finished then return nil, err or finish_err end
        return true, nil, known
    end
    -- Non-destructive consistent snapshot. M3-06 owns durable spool + acknowledgement/release.
    function counter:snapshot(minute)
        if not integer(minute) or minute % 60 ~= 0 or minute + 60 > self.clock() then
            return nil, 'minute not ended'
        end
        local revision = self.dict:get('revision:' .. minute) or 0
        if self.dict:get('release:' .. minute) then return nil, 'release in progress' end
        if (self.dict:get('incoming') or 0) ~= 0 or (self.dict:get('writers:' .. minute) or 0) ~= 0 then
            return nil, 'writers active'
        end
        local result, peaks = {}, {}
        local names = self.dict:get_keys(0)
        for _, name in ipairs(names) do
            local stamp, kind, id = name:match('^peak:(%d+):(%a+):(%d+):%d+$')
            if tonumber(stamp) == minute then
                local key = stamp .. ':' .. kind .. ':' .. id
                peaks[key] = math.max(peaks[key] or 0, self.dict:get(name) or 0)
            end
        end
        for _, name in ipairs(names) do
            local stamp, kind, id = name:match('^bucket:(%d+):(%a+):(%d+)$')
            if tonumber(stamp) == minute then
                local key = stamp .. ':' .. kind .. ':' .. id
                if self.dict:get(name) ~= 0 then return nil, 'invalid bucket' end
                local row = { resource_type = kind, resource_id = id, minute = minute,
                    peak_connections = peaks[key] or 0 }
                for _, field in ipairs(fields) do row[field] = self.dict:get(field .. ':' .. key) or 0 end
                result[#result + 1] = row
            end
        end
        if (self.dict:get('incoming') or 0) ~= 0 or (self.dict:get('writers:' .. minute) or 0) ~= 0
            or (self.dict:get('revision:' .. minute) or 0) ~= revision then
            return nil, 'snapshot changed'
        end
        table.sort(result, function(a, b)
            return a.resource_type .. ':' .. a.resource_id < b.resource_type .. ':' .. b.resource_id
        end)
        return result, nil, revision
    end
    -- Seal only ended minutes. Old workers finish before the stable snapshot is handed off.
    function counter:seal(minute)
        if not integer(minute) or minute % 60 ~= 0 or minute + 60 > self.clock() then
            return nil, 'minute not ended'
        end
        local previous = self.dict:get('sealed_through') or 0
        if minute > previous then
            local ok, err = self.dict:safe_set('sealed_through', minute)
            if not ok then return nil, err end
        end
        if (self.dict:get('incoming') or 0) ~= 0 or (self.dict:get('writers:' .. minute) or 0) ~= 0 then
            return nil, 'writers active'
        end
        return true
    end
    function counter:minutes()
        local result, seen = {}, {}
        for _, name in ipairs(self.dict:get_keys(0)) do
            local minute = tonumber(name:match('^revision:(%d+)$') or name:match('^release:(%d+)$'))
            if minute and not seen[minute] and minute + 60 <= self.clock() then
                seen[minute] = true
                result[#result + 1] = minute
            end
        end
        table.sort(result)
        return result
    end
    -- U-044: even a previously invalid/partial bucket must expire. Only an alarm
    -- summary is returned; unknown totals aren't disguised as billable zeroes.
    function counter:expiry_summary(minute)
        if not integer(minute) or minute + 60 + 86400 > self.clock() then
            return nil, 'minute not expired'
        end
        local ok, err = self:seal(minute)
        if not ok then return nil, err end
        local revision = self.dict:get('revision:' .. minute) or self.dict:get('release:' .. minute) or 0
        local rows, billed, sent, incomplete = 0, 0, 0, false
        for _, name in ipairs(self.dict:get_keys(0)) do
            local stamp, kind, id = name:match('^bucket:(%d+):(%a+):(%d+)$')
            if tonumber(stamp) == minute then
                rows = rows + 1
                local key = stamp .. ':' .. kind .. ':' .. id
                local b, s = self.dict:get('body_bytes_out:' .. key), self.dict:get('bytes_out:' .. key)
                if self.dict:get(name) ~= 0 or not integer(b) or not integer(s)
                    or b > MAX - billed or s > MAX - sent then incomplete = true
                else billed, sent = billed + b, sent + s end
            end
        end
        if (self.dict:get('revision:' .. minute) or self.dict:get('release:' .. minute) or 0) ~= revision
            or (self.dict:get('incoming') or 0) ~= 0 or (self.dict:get('writers:' .. minute) or 0) ~= 0 then
            return nil, 'summary changed'
        end
        return { rows = rows, body_bytes_out = incomplete and 'unknown' or string.format('%.0f', billed),
            bytes_out = incomplete and 'unknown' or string.format('%.0f', sent),
            incomplete = incomplete }, nil, revision
    end
    -- The Agent calls this ONLY after fsync of a full snapshot or an U-044 expiry summary.
    -- A release marker makes an interrupted purge resumable without treating partial data as new.
    function counter:release(minute, revision)
        if not integer(revision) then return nil, 'invalid revision' end
        local ok, err = self:seal(minute)
        if not ok then return nil, err end
        local marker = 'release:' .. minute
        local releasing = self.dict:get(marker)
        local current = self.dict:get('revision:' .. minute)
        if releasing and releasing ~= revision then return nil, 'release conflict' end
        if not releasing and current and current ~= revision then return nil, 'snapshot changed' end
        ok, err = self.dict:safe_set(marker, revision)
        if not ok then return nil, err end
        local stamp = tostring(minute)
        for _, name in ipairs(self.dict:get_keys(0)) do
            local n = name:match('^[^:]+:(%d+):')
            if n == stamp then self.dict:delete(name) end
        end
        self.dict:delete('writers:' .. minute)
        self.dict:delete('revision:' .. minute)
        self.dict:delete(marker)
        return true
    end
    return counter
end
local instance
function M.instance()
    if not instance then
        local stream = ngx.config.subsystem == 'stream'
        local ffi = require('ffi')
        ffi.cdef('int kill(int pid, int sig);')
        local monitor = package_monitor.instance()
        local clock = ngx.now
        if monitor then clock = function() ngx.update_time(); return ngx.now() end end
        instance = M.new(ngx.shared[stream and 'cdn_stream_metering' or 'cdn_metering'],
            ngx.shared[stream and 'cdn_stream_conn' or 'cdn_conn'], clock, ngx.worker.pid(),
            function(pid) return ffi.C.kill(pid, 0) == 0 or ffi.errno() ~= 3 end, monitor)
    end
    return instance
end
local function report(ok, err)
    if not ok then ngx.log(ngx.ERR, 'CDN_METERING_FAILED: ', err) end
    return ok
end
function M.enter(kind, resource)
    local ctx, var, counter = ngx.ctx, ngx.var, M.instance()
    local id, package_id = resource.id, resource.user_package_id
    if kind == 'site' then
        -- Keep the original metering identity across nginx internal redirects.
        if (var.cdn_metering_resource or '') ~= '' then return end
        var.cdn_metering_resource = id .. ':' .. package_id
    end
    local ok, err = counter:enter(kind, id, package_id)
    if not ok and counter.monitor then counter.monitor:untracked(1) end
    local reservation = ok and 'tracked' or 'untracked'
    if kind == 'site' then var.cdn_metering_reservation = reservation
    else ctx.cdn_metering_reservation = reservation end
    return report(ok, err)
end
local function bytes(value)
    if not value or value == '-' then return 0 end
    local sum = 0
    for n in tostring(value):gmatch('%d+') do sum = sum + tonumber(n) end
    return sum
end
function M.log()
    local ctx, var = ngx.ctx, ngx.var
    local resource = ctx.cdn_resource
    local stream = ngx.config.subsystem == 'stream'
    local kind, id, package_id, reservation
    if stream then
        if not resource then return end
        kind, id, package_id = 'stream', resource.id, resource.user_package_id
        reservation = ctx.cdn_metering_reservation
    else
        kind = 'site'
        id, package_id = (var.cdn_metering_resource or ''):match('^(%d+):(%d+)$')
        if not id then return end
        reservation = var.cdn_metering_reservation
    end
    local body = stream and bytes(var.bytes_sent) or bytes(var.body_bytes_sent)
    local values = { requests = 1, body_bytes_out = ctx.cdn_billable == false and 0 or body,
        bytes_out = bytes(var.bytes_sent), bytes_in = bytes(stream and var.bytes_received or var.request_length),
        origin_bytes = bytes(var.upstream_bytes_received) + bytes(var.cdn_slice_bytes),
        cache_hits = not stream and var.upstream_cache_status == 'HIT' and 1 or 0,
        blocked = ctx.cdn_blocked and 1 or 0 }
    if not stream then
        local class = math.floor((tonumber(var.status) or 0) / 100)
        if class >= 2 and class <= 5 then values['status_' .. class .. 'xx'] = 1 end
    end
    local counter = M.instance()
    local ok, err = counter:record(kind, id, values, package_id)
    report(ok, err)
    if reservation == 'tracked' then
        ok, err = counter:leave(kind, id, package_id)
        if not ok and counter.monitor then counter.monitor:invalid_activity() end
        report(ok, err)
    elseif reservation == 'untracked' and counter.monitor then
        counter.monitor:untracked(-1)
    end
end
function M.package_activity()
    local counter = M.instance()
    local monitor = counter.monitor
    if not monitor then return nil end
    local _, packages, known = counter:active()
    local workers = monitor:known_workers(counter.alive)
    return monitor:receipt(counter.clock(), packages, known and workers)
end
function M.start()
    local monitor = package_monitor.instance()
    if monitor then monitor:register(ngx.worker.pid()) end
    if ngx.worker.id() ~= 0 then return end
    local ok, err = ngx.timer.every(1, function(premature)
        if premature then return end
        local counter = M.instance()
        local good, reason, known = counter:sample()
        report(good, reason)
        if monitor then
            local workers, older = monitor:known_workers(counter.alive)
            monitor:observe(counter.clock(), good and known and workers and not older)
        end
    end)
    assert(ok, err)
end
return M
