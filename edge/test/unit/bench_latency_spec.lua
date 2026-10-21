describe("M0-11B auxiliary latency statistics", function()
    it("reports microsecond percentiles only after completion without request hooks", function()
        local output, percentiles = {}, {}
        local environment = setmetatable({
            io = { write = function(value) output[#output + 1] = value end },
        }, { __index = _G })
        local chunk = assert(loadfile("bench/latency.lua"))
        setfenv(chunk, environment)()
        assert.is_nil(rawget(environment, "request"))
        assert.is_nil(rawget(environment, "response"))
        assert.is_nil(rawget(environment, "init"))
        assert.are.equal(0, #output)
        environment.done({ requests = 123 }, {
            percentile = function(_, value)
                percentiles[#percentiles + 1] = value
                return value * 1000
            end,
        })
        assert.are.same({ 50, 95, 99 }, percentiles)
        assert.are.equal(
            'BENCH_LATENCY {"requests":123,"p50_us":50000.000,"p95_us":95000.000,"p99_us":99000.000}\n',
            output[1])
    end)
end)
