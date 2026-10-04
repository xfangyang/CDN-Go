-- M0-09：JA3 编码与原始 ClientHello 读取分离。 / Keep encoding independent of NGINX.
local M = {}

local function uint16(s, i)
    local hi, lo = s:byte(i, i + 1)
    if not lo then
        return nil, "truncated uint16"
    end
    return hi * 256 + lo
end

local function grease(value)
    return value % 256 == math.floor(value / 256) and value % 16 == 10
end

local function words(bytes)
    if #bytes % 2 ~= 0 then
        return nil, "odd uint16 vector"
    end
    local result = {}
    for i = 1, #bytes, 2 do
        local value = uint16(bytes, i)
        if not grease(value) then
            result[#result + 1] = tostring(value)
        end
    end
    return table.concat(result, "-")
end

function M.encode(version, ciphers, extensions)
    if type(version) ~= "number" or version < 0 or version > 65535 or version % 1 ~= 0
        or type(ciphers) ~= "string" or type(extensions) ~= "string" then
        return nil, "invalid ClientHello fields"
    end
    local cipher_text, err = words(ciphers)
    if not cipher_text then
        return nil, err
    end
    local types, groups, points = {}, "", ""
    local i = 1
    while i <= #extensions do
        if #extensions - i + 1 < 4 then
            return nil, "truncated extension header"
        end
        local kind, length = uint16(extensions, i), uint16(extensions, i + 2)
        i = i + 4
        if length > #extensions - i + 1 then
            return nil, "truncated extension body"
        end
        if not grease(kind) then
            types[#types + 1] = tostring(kind)
        end
        local data = extensions:sub(i, i + length - 1)
        if kind == 10 then
            local size = uint16(data, 1)
            if not size or size ~= length - 2 then
                return nil, "invalid supported groups length"
            end
            groups, err = words(data:sub(3))
            if not groups then
                return nil, err
            end
        elseif kind == 11 then
            if data:byte(1) ~= length - 1 then
                return nil, "invalid EC point formats length"
            end
            local formats = {}
            for j = 2, #data do
                formats[#formats + 1] = tostring(data:byte(j))
            end
            points = table.concat(formats, "-")
        end
        i = i + length
    end
    return table.concat({ tostring(version), cipher_text, table.concat(types, "-"), groups, points }, ",")
end

-- M0-09：只在 ClientHello 阶段调用，指针立即复制，不跨回调持有。 / Copy borrowed bytes immediately.
function M.capture()
    if ngx.get_phase() ~= "ssl_client_hello" then
        return nil, "ClientHello phase required"
    end
    local ffi = require "ffi"
    local base = require "resty.core.base"
    ffi.cdef [[
        int ngx_http_cdn_ffi_client_hello(ngx_http_request_t *r, unsigned int *version,
            const unsigned char **ciphers, size_t *ciphers_len,
            const unsigned char **extensions, size_t *extensions_len, char **err);
    ]]
    local version = ffi.new("unsigned int[1]")
    local ciphers, extensions = ffi.new("const unsigned char *[1]"), ffi.new("const unsigned char *[1]")
    local cn, en, err = ffi.new("size_t[1]"), ffi.new("size_t[1]"), ffi.new("char *[1]")
    local rc = ffi.C.ngx_http_cdn_ffi_client_hello(base.get_request(), version, ciphers, cn, extensions, en, err)
    if rc ~= 0 then
        return nil, err[0] ~= nil and ffi.string(err[0]) or "ClientHello read failed"
    end
    local raw, encode_err = M.encode(tonumber(version[0]), ffi.string(ciphers[0], cn[0]),
        en[0] == 0 and "" or ffi.string(extensions[0], en[0]))
    if not raw then
        return nil, encode_err
    end
    return raw, ngx.md5(raw)
end

return M
