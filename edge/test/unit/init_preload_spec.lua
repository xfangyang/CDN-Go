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

    -- §9.4 (found on a real node): the second layer failed with "module 'ngx.balancer' not found".
    it("preloads every resty and ngx library required inside a function", function()
        local init = read("lua/cdn/init.lua")
        local list = assert(io.popen("find lua/cdn -name '*.lua'"))
        local count = 0
        for path in list:lines() do
            for line in (read(path) .. "\n"):gmatch("([^\n]*)\n") do
                local module = line:match("^%s+.-require%(?%s*'(resty%.[%w_%.]+)'")
                    or line:match("^%s+.-require%(?%s*'(ngx%.[%w_%.]+)'")
                if module and path ~= "lua/cdn/init.lua" then
                    count = count + 1
                    assert.is_truthy(init:find("'" .. module .. "'", 1, true),
                        module .. " (" .. path .. ") is required while serving but not preloaded by cdn.init")
                end
            end
        end
        list:close()
        assert.is_true(count >= 3)
    end)
end)
