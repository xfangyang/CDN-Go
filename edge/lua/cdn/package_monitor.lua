-- U-082: observe active requests and retain only recent, covered visitor minutes.
local M = {}
local json = require('cjson.safe')
local Monitor = {}
Monitor.__index = Monitor
local prefix = 'package-monitor:'
local epoch_key, serial_key = prefix .. 'epoch', prefix .. 'serial'
local loss_key, untracked_key, invalid_key = prefix .. 'loss', prefix .. 'untracked', prefix .. 'invalid'
local max = 9007199254740991
local retention = 240 -- Covers the full minute and its two-minute freshness window.

local function integer(n) return type(n) == 'number' and n >= 0 and n <= max and n % 1 == 0 end
local function decimal(n) return string.format('%.0f', n) end
local function warn(err) ngx.log(ngx.ERR, 'CDN_PACKAGE_MONITOR_FAILED: ', err) end

function M.worker_key(pid) return prefix .. 'worker:' .. pid end

function M.new(dict, connections, epoch, packages, version, digest)
    return setmetatable({ dict = dict, connections = connections, epoch = epoch, packages = packages,
        version = version, digest = digest }, Monitor)
end

local configured
function M.configure(policy)
    configured = nil
    local stream = ngx.config.subsystem == 'stream'
    local dict = ngx.shared[stream and 'cdn_stream_metering' or 'cdn_metering']
    local connections = ngx.shared[stream and 'cdn_stream_conn' or 'cdn_conn']
    for _, key in ipairs({ epoch_key, serial_key, loss_key, untracked_key, invalid_key, 'incoming' }) do
        local ok, err = dict:safe_add(key, 0)
        if not ok and err ~= 'exists' then warn(err); return end
    end
    local epoch, err = dict:incr(epoch_key, 1)
    if not integer(epoch) then warn(err or 'invalid activation'); return end
    if policy.value.node.type ~= 'L1' then return end -- L2 responses are internal L1 hops.
    local packages, seen = {}, {}
    for _, resource in ipairs(stream and policy.value.streams or policy.value.sites) do
        local id = resource.user_package_id
        if not seen[id] then seen[id] = true; packages[#packages + 1] = id end
    end
    table.sort(packages)
    configured = M.new(dict, connections, epoch, packages, policy.version, policy.digest)
end

function M.instance() return configured end

function Monitor:register(pid)
    local serial, err = self.dict:incr(serial_key, 1)
    if not integer(serial) then warn(err or 'invalid worker serial'); return end
    local tag = decimal(self.epoch) .. ':' .. decimal(serial)
    local ok
    ok, err = self.connections:safe_set(M.worker_key(pid), tag)
    if not ok then warn(err); return end
    self.worker_tag = tag
end

-- The pinned OpenResty process list can contain nginx cache helpers. Only
-- their exact nginx titles let an unregistered live PID be excluded.
local function cache_helper(pid)
    local file = io.open('/proc/' .. pid .. '/cmdline', 'rb')
    if not file then return false end
    local title = file:read(80) or ''
    local closed, err = file:close()
    if not closed then warn(err); return false end
    return title:match('^nginx: cache manager process%z') or title:match('^nginx: cache loader process%z')
end

function Monitor:workers(pids, count, alive, helper)
    -- The pinned API silently truncates its process list at this capacity.
    if not pids or not count or count < 1 or #pids >= count * 4 then return false, false end
    local current, older, seen = 0, false, {}
    local epoch_prefix = decimal(self.epoch) .. ':'
    for _, pid in ipairs(pids) do
        if not seen[pid] and alive(pid) then
            seen[pid] = true
            local tag = self.connections:get(M.worker_key(pid))
            if type(tag) == 'string' and tag:sub(1, #epoch_prefix) == epoch_prefix then
                current = current + 1
            elseif tag then
                older = true
            elseif not helper(pid) and alive(pid) then
                return false, false
            end
        end
    end
    return current == count, older
end

function Monitor:known_workers(alive)
    return self:workers(ngx.worker.pids(), ngx.worker.count(), alive, cache_helper)
end

function Monitor:invalidate(err)
    local n, reason = self.dict:incr(loss_key, 1)
    if not integer(n) then warn(reason or 'invalid loss counter') end
    if err then warn(err) end
end

function Monitor:untracked(delta)
    local n, err = self.dict:incr(untracked_key, delta)
    if integer(n) then return end
    warn(err or 'invalid untracked count')
    self:invalid_activity()
end

function Monitor:invalid_activity()
    local ok, err = self.dict:safe_set(invalid_key, 1)
    if not ok then warn(err) end
end

local function byte_key(self, minute, id) return prefix .. 'bytes:' .. self.epoch .. ':' .. minute .. ':' .. id end
local function proof_key(self, minute) return prefix .. 'covered:' .. self.epoch .. ':' .. minute end

function Monitor:record(minute, id, bytes)
    if self.dict:get(epoch_key) ~= self.epoch then self:invalidate(); return end
    if self.dict:get(proof_key(self, minute)) then
        self:invalidate('clock returned to a covered minute')
        return
    end
    local key = byte_key(self, minute, id)
    local n, err = self.dict:incr(key, bytes)
    if not n and err == 'not found' then
        local ok
        ok, err = self.dict:safe_add(key, bytes, retention)
        if ok then n = bytes
        elseif err == 'exists' then n, err = self.dict:incr(key, bytes) end
    end
    if not integer(n) then self:invalidate(err or 'invalid package byte count') end
end

function Monitor:observe(now, healthy)
    if self.dict:get(epoch_key) ~= self.epoch then return end
    local minute = math.floor(now / 60) * 60
    if self.observed_at and now < self.observed_at then self:invalidate() end
    local loss = self.dict:get(loss_key)
    if not healthy or not self.observed_at or now < self.observed_at or now - self.observed_at > 3
        or not integer(loss) or loss ~= self.observed_loss then
        self.coverage_start = minute + 60
    end
    self.observed_at, self.observed_loss = now, loss
    local ended = minute - 60
    local proof = proof_key(self, ended)
    local writers = 'writers:' .. ended
    if not healthy or ended < self.coverage_start or self.dict:get(proof) or self.dict:get('incoming') ~= 0
        or (self.dict:get(writers) or 0) ~= 0 then return end
    local rows = {}
    for _, id in ipairs(self.packages) do
        local n = self.dict:get(byte_key(self, ended, id)) or 0
        if not integer(n) then return end
        rows[#rows + 1] = { user_package_id = id, bytes_out = decimal(n) }
    end
    if self.dict:get(epoch_key) ~= self.epoch or self.dict:get(loss_key) ~= loss or self.dict:get('incoming') ~= 0
        or (self.dict:get(writers) or 0) ~= 0 then return end
    local payload, err = json.encode({ loss = decimal(loss), packages = rows })
    if not payload then warn(err); return end
    local ok
    ok, err = self.dict:safe_add(proof, payload, retention)
    if not ok and err ~= 'exists' then warn(err) end
end

function Monitor:receipt(now, counts, trustworthy)
    if self.dict:get(epoch_key) ~= self.epoch then return nil end
    local result = { config_version = self.version, config_sha256 = self.digest, user_package_ids = self.packages,
        traffic_minutes = {} }
    if trustworthy and self.dict:get(untracked_key) == 0 and self.dict:get(invalid_key) == 0 then
        result.sampled_at_ms, result.connections = decimal(math.floor(now * 1000)), {}
        for _, id in ipairs(self.packages) do
            local count = counts[id] or 0
            if not integer(count) then result.sampled_at_ms, result.connections = nil, nil; break end
            result.connections[#result.connections + 1] = { user_package_id = id, connections = decimal(count) }
        end
    end
    local loss = self.dict:get(loss_key)
    for age = 1, 3 do
        local minute = math.floor(now / 60) * 60 - age * 60
        if minute + 60 >= now - 120 and integer(loss) then
            local raw = self.dict:get(proof_key(self, minute))
            local proof = raw and json.decode(raw)
            if proof and proof.loss == decimal(loss) then
                result.traffic_minutes[#result.traffic_minutes + 1] = { minute = minute, packages = proof.packages }
            end
        end
    end
    if self.dict:get(loss_key) ~= loss then result.traffic_minutes = {} end
    if self.dict:get(epoch_key) ~= self.epoch then return nil end
    return result
end

return M
