-- M3-04: load while the master still has access to private generation files.
-- Each worker inherits an immutable policy; a reload never changes old workers' routing.
local M = {}
function M.load(path, version, digest, page)
    local file = assert(io.open(path, 'rb'))
    local raw = assert(file:read('*a'))
    assert(file:close())
    local value = assert(require('cjson.safe').decode(raw))
    assert(value.schema_version == 1 and type(value.node) == 'table')
    local html = assert(io.open(page, 'rb'))
    M.page = assert(html:read('*a'))
    assert(html:close())
    M.value, M.version, M.digest = value, version, digest
    -- Replace one bounded current-policy value; old workers keep their inherited snapshot.
    -- safe_set must fail rather than evict unrelated state when the configured zone is too small.
    local current = assert(require('cjson.safe').encode({ version = version, digest = digest, config = value }))
    assert(ngx.shared.cdn_policy:safe_set('current_json', current))
end
return M
