-- M0-09：使用固定 v4 ABI，错误不当作检测阴性。 / Never treat a library error as benign.
local M = {}

local function result(value)
    if value == 1 then
        return true
    elseif value == 0 then
        return false
    end
    return nil, "libinjection detection failed"
end

function M.new(adapter)
    local detector = {}
    function detector.sqli(data)
        if type(data) ~= "string" then
            return nil, "input must be a string"
        end
        return result(adapter.sqli(data, #data))
    end
    function detector.xss(data)
        if type(data) ~= "string" then
            return nil, "input must be a string"
        end
        return result(adapter.xss(data, #data))
    end
    return detector
end

function M.load(path)
    local ffi = require "ffi"
    ffi.cdef [[
        const char *libinjection_version(void);
        int libinjection_sqli(const char *s, size_t slen, char fingerprint[]);
        int libinjection_xss(const char *s, size_t slen);
    ]]
    local ok, lib = pcall(ffi.load, path)
    if not ok then
        return nil, "libinjection load failed: " .. tostring(lib)
    end
    if ffi.string(lib.libinjection_version()) ~= "4.0.0" then
        return nil, "unexpected libinjection version"
    end
    return M.new({
        sqli = function(data, size)
            local fingerprint = ffi.new("char[8]")
            return lib.libinjection_sqli(data, size, fingerprint)
        end,
        xss = function(data, size)
            return lib.libinjection_xss(data, size)
        end,
    })
end

return M
