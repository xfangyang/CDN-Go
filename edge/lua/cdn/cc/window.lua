-- M7-02: sliding-window counters on an Nginx shared dict (or any table with the same
-- incr/get/set calls). The count is the current fixed bucket plus the previous bucket
-- weighted by how much of it still overlaps the window, so a burst split across a
-- bucket boundary is still seen. / §9.12 请求频率
local M = {}

-- hit adds one to key and returns the estimated number of hits in the last
-- window seconds, counting this one.
function M.hit(dict, key, window, now)
    local bucket = math.floor(now / window)
    local current = assert(dict:incr(key .. ':' .. bucket, 1, 0, window * 2))
    local previous = dict:get(key .. ':' .. (bucket - 1)) or 0
    local elapsed = now - bucket * window
    return current + previous * (1 - elapsed / window)
end

-- peek is hit without adding.
function M.peek(dict, key, window, now)
    local bucket = math.floor(now / window)
    local current = dict:get(key .. ':' .. bucket) or 0
    local previous = dict:get(key .. ':' .. (bucket - 1)) or 0
    return current + previous * (1 - (now - bucket * window) / window)
end

-- reset forgets the counts of key (the current and the previous bucket).
function M.reset(dict, key, window, now)
    local bucket = math.floor(now / window)
    dict:delete(key .. ':' .. bucket)
    dict:delete(key .. ':' .. (bucket - 1))
end

return M
