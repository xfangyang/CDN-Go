-- M0-11B auxiliary statistics only: no request/response hooks and no payload changes.
-- Formal acceptance keeps the exact public wrk command without this script.
function done(summary, latency)
    io.write(string.format(
        'BENCH_LATENCY {"requests":%d,"p50_us":%.3f,"p95_us":%.3f,"p99_us":%.3f}\n',
        summary.requests, latency:percentile(50), latency:percentile(95), latency:percentile(99)))
end
