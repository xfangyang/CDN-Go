-- R-PKG-11: active HTTP requests share one counter per sold package and node.
local M = {}

local function release(dict, key)
    local active, err = dict:incr(key, -1)
    if not active or active < 0 then
        ngx.log(ngx.ERR, 'CDN_PACKAGE_CONNECTION_COUNTER_FAILED: ', err or 'negative active count')
    end
end

function M.enter(site)
    local reservation = ngx.var.cdn_package_connection_key
    if reservation and reservation ~= '' then return true end
    local limit = site.package_connection_limit or 0
    local dict, key = ngx.shared.cdn_conn, 'package:' .. site.user_package_id
    -- Check full counters without temporarily taking another slot. The increment
    -- below still checks the limit to arbitrate concurrent admissions.
    if limit > 0 and (dict:get(key) or 0) >= limit then return false end
    local active, err = dict:incr(key, 1)
    if not active and err == 'not found' then
        local added
        added, err = dict:safe_add(key, 1)
        if added then active = 1
        elseif err == 'exists' then active, err = dict:incr(key, 1) end
    end
    if not active then
        ngx.log(ngx.ERR, 'CDN_PACKAGE_CONNECTION_COUNTER_FAILED: ', err)
        return limit == 0
    end
    if limit > 0 and active > limit then
        release(dict, key)
        return false
    end
    -- An internal redirect clears ngx.ctx but preserves indexed nginx variables.
    ngx.var.cdn_package_connection_key = key
    return true
end

function M.leave()
    local key = ngx.var.cdn_package_connection_key
    if not key or key == '' then return end
    ngx.var.cdn_package_connection_key = ''
    -- Deleting a zero counter would race a new worker acquiring its first slot.
    release(ngx.shared.cdn_conn, key)
end

return M
