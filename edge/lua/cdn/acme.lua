-- M6-06/R-CERT-03: answer HTTP-01 challenges from tokens the Agent writes
-- under $cdn_acme_dir (ACME_HTTP_TOKEN node task). Unknown tokens get 404.
local M = {}

local PREFIX = "/.well-known/acme-challenge/"

-- token returns the challenge token of a request path, or nil.
function M.token(uri)
    if type(uri) ~= "string" or uri:sub(1, #PREFIX) ~= PREFIX then
        return nil
    end
    local token = uri:sub(#PREFIX + 1)
    if #token < 16 or #token > 256 or token:find("[^%w_%-]") then
        return nil
    end
    return token
end

-- read returns the stored key authorization, or nil.
function M.read(dir, token)
    if type(dir) ~= "string" or dir == "" or not token then
        return nil
    end
    local file = io.open(dir .. "/" .. token, "rb")
    if not file then
        return nil
    end
    local body = file:read(512)
    file:close()
    if not body or body:sub(1, #token + 1) ~= token .. "." then
        return nil
    end
    return body
end

function M.serve()
    local body = M.read(ngx.var.cdn_acme_dir, M.token(ngx.var.uri))
    if not body then
        return ngx.exit(ngx.HTTP_NOT_FOUND)
    end
    ngx.header["Content-Type"] = "text/plain"
    ngx.header["Cache-Control"] = "no-store"
    ngx.print(body)
    return ngx.exit(ngx.HTTP_OK)
end

return M
