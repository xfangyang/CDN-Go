local injection = require "cdn.waf.libinjection"

describe("M0-09 libinjection adapter", function()
    it("passes the exact byte length including embedded NUL", function()
        local input = "hello\0世界"
        local detector = injection.new({
            sqli = function(data, size)
                assert.equal(input, data)
                assert.equal(#input, size)
                return 1
            end,
            xss = function(data, size)
                assert.equal("", data)
                assert.equal(0, size)
                return 0
            end,
        })
        assert.is_true(detector.sqli(input))
        assert.is_false(detector.xss(""))
    end)

    it("propagates ERROR and unknown results without permitting the input", function()
        for _, value in ipairs({ -1, 2 }) do
            local detector = injection.new({ sqli = function() return value end,
                xss = function() return value end })
            for _, check in ipairs({ detector.sqli, detector.xss }) do
                local matched, err = check("test")
                assert.is_nil(matched)
                assert.equal("libinjection detection failed", err)
                assert.is_nil(check(nil))
            end
        end
    end)
end)
