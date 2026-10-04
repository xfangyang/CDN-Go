local fingerprint = require "cdn.fingerprint"

local function u16(n)
    return string.char(math.floor(n / 256), n % 256)
end

local function ext(kind, data)
    return u16(kind) .. u16(#data) .. data
end

describe("M0-09 JA3 encoding", function()
    it("preserves unknown extensions and wire order, excluding GREASE", function()
        local extensions = ext(0x1a1a, "") .. ext(65000, "test")
            .. ext(10, u16(6) .. u16(0x2a2a) .. u16(29) .. u16(23))
            .. ext(11, string.char(2, 0, 1)) .. ext(43, string.char(2, 3, 4))
        assert.equal("771,4865-49199,65000-10-11-43,29-23,0-1",
            fingerprint.encode(771, u16(0x0a0a) .. u16(4865) .. u16(49199), extensions))
    end)

    it("retains legacy version for TLS 1.3 and permits no extensions", function()
        assert.equal("771,4865,,,", fingerprint.encode(771, u16(4865), ""))
        assert.equal("770,47,,,", fingerprint.encode(770, u16(47), ""))
    end)

    it("does not truncate cipher lists above the upstream 128-entry buffer", function()
        local ciphers, expected = {}, {}
        for i = 1, 256 do
            ciphers[i], expected[i] = u16(i), tostring(i)
        end
        assert.equal("771," .. table.concat(expected, "-") .. ",,,",
            fingerprint.encode(771, table.concat(ciphers), ""))
    end)

    it("rejects truncated and inconsistent length prefixes", function()
        local cases = { "\0", ext(10, "\0"), ext(10, "\0\2\0"),
            ext(11, ""), ext(11, "\2\0"), "\0\10\0\4\0" }
        for _, value in ipairs(cases) do
            local raw, err = fingerprint.encode(771, u16(47), value)
            assert.is_nil(raw)
            assert.is_string(err)
        end
        assert.is_nil(fingerprint.encode(771, "\0", ""))
        assert.is_nil(fingerprint.encode(-1, "", ""))
    end)
end)
