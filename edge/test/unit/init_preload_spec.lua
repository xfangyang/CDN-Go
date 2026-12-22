-- S8 / R-CERT-03: workers cannot read the root-only runtime, so every module a
-- site template requires lazily must be preloaded by cdn.init (found on a real
-- node: module 'cdn.acme' not found broke HTTP-01 validation).
local function read(path)
    local file = assert(io.open(path, "rb"))
    local body = file:read("*a")
    file:close()
    return body
end

describe("cdn.init preload", function()
    it("loads every module that templates require", function()
        local init = read("lua/cdn/init.lua")
        local lazy = {}
        for _, name in ipairs({ "http-proxy", "default-http", "default-https", "site", "stream" }) do
            local ok, body = pcall(read, "templates/" .. name .. ".conf.tmpl")
            if ok then
                for module in body:gmatch("require%('(cdn%.[%w_]+)'%)") do
                    lazy[module] = true
                end
            end
        end
        local count = 0
        for module in pairs(lazy) do
            count = count + 1
            if module ~= "cdn.init" then
                assert.is_truthy(init:find("require('" .. module .. "')", 1, true),
                    module .. " is required by a template but not preloaded by cdn.init")
            end
        end
        assert.is_true(count > 0)
    end)

    -- M7-04 / R-CC-02: on a real node the guard silently did nothing because a worker could not load ngx.ssl.
    it("preloads ngx.ssl for the TLS handshake guard", function()
        local init = read("lua/cdn/init.lua")
        assert.is_truthy(init:find("pcall(require, 'ngx.ssl')", 1, true))
    end)
end)
