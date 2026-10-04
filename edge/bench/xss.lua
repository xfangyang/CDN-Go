-- M0-11A / 17.3: independent IDs across phases, threads and requests.
-- Execution is reserved for the real M7 WAF; this file is only parsed in M0.
local threads = {}
local thread_count = 0
local sequence = 0
local prefix
bench_responses = 0
bench_unexpected = 0

function setup(thread)
    thread_count = thread_count + 1
    thread:set("bench_thread_id", thread_count)
    threads[#threads + 1] = thread
end

function init(args)
    assert(args[1] and args[1]:match("^%d+$"), "numeric run and phase ID required")
    assert(bench_thread_id >= 1 and bench_thread_id <= 8, "expected exactly 8 wrk threads")
    prefix = args[1] .. string.format("%02d", bench_thread_id)
end

local function next_id()
    sequence = sequence + 1
    assert(sequence <= 999999999999, "request sequence exhausted")
    return prefix .. string.format("%012d", sequence)
end

function request()
    local id = next_id()
    local body = '{"comment":"<script>alert(' .. id .. ')</script>"}'
    return wrk.format("POST", "/waf-perf", { ["Content-Type"] = "application/json" }, body)
end

function response(status)
    bench_responses = bench_responses + 1
    if status ~= 403 then bench_unexpected = bench_unexpected + 1 end
end

function done(summary, latency)
    local responses, unexpected = 0, 0
    for _, thread in ipairs(threads) do
        responses = responses + thread:get("bench_responses")
        unexpected = unexpected + thread:get("bench_unexpected")
    end
    io.write(string.format(
        'BENCH_RESULT {"responses":%d,"unexpected_status":%d,"requests":%d,' ..
        '"p50_us":%.3f,"p95_us":%.3f,"p99_us":%.3f}\n',
        responses, unexpected, summary.requests, latency:percentile(50),
        latency:percentile(95), latency:percentile(99)))
end
