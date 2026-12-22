std = "luajit"
max_line_length = 120
files["lua/cdn/fingerprint.lua"] = { globals = { "ngx" } }
-- M3-04/05: OpenResty provides the documented request/shared-dict APIs.
files["lua/cdn/policy.lua"] = { read_globals = { "ngx" } }
files["lua/cdn/health.lua"] = { read_globals = { "ngx" } }
files["lua/cdn/router.lua"] = { globals = { "ngx" } }
files["test/unit/**/*.lua"] = { std = "luajit+busted" }
-- M0-11A: nginx and wrk supply these documented callbacks/thread exchange globals.
files["bench/js-challenge.lua"] = { globals = { "ngx" } }
files["bench/latency.lua"] = { globals = { "done" } }
for _, filename in ipairs({ "normal", "sqli", "xss" }) do
    files["bench/" .. filename .. ".lua"] = {
        read_globals = { "wrk", "bench_thread_id" },
        globals = { "setup", "init", "request", "response", "done", "bench_responses", "bench_unexpected" },
    }
end

for _, module in ipairs({ "init", "error_page", "metering", "logger", "redact", "package_limit", "package_monitor", "firewall_rpc", "tls_guard" }) do
    files["lua/cdn/" .. module .. ".lua"] = { globals = { "ngx" } }
end

files["lua/cdn/metering_rpc.lua"] = { globals = { "ngx" } }
for _, module in ipairs({ "acme", "cache", "l2", "l2_schema", "proxy", "site_rules" }) do
    files["lua/cdn/" .. module .. ".lua"] = { globals = { "ngx" } }
end
-- M7-02: CC challenge pages and tables carry long literal lines.
files["lua/cdn/cc/*.lua"] = { globals = { "ngx" }, max_line_length = 170 }
files["test/unit/cc_*.lua"] = { std = "luajit+busted", max_line_length = 170, globals = { "ngx" } }
files["test/unit/sha256_pure.lua"] = { max_line_length = 170 }
files["test/unit/md5_pure.lua"] = { max_line_length = 170 }
-- M7-08: the WAF glue reads and writes the request through ngx; the module and test tables hold long literal lists.
files["lua/cdn/waf/access.lua"] = { globals = { "ngx" }, max_line_length = 140 }
files["lua/cdn/waf/rules.lua"] = { globals = { "ngx" }, max_line_length = 140 }
files["lua/cdn/waf/engine.lua"] = { max_line_length = 140 }
files["lua/cdn/waf/modules/*.lua"] = { max_line_length = 170 }
files["test/unit/waf_*.lua"] = { std = "luajit+busted", max_line_length = 200, globals = { "ngx" } }
-- M7-11: the evaluation script is a command line program.
files["test/waf-corpus/eval.lua"] = { std = "luajit", globals = {}, read_globals = { "arg" }, max_line_length = 200 }
files["test/unit/waf_corpus_spec.lua"] = { std = "luajit+busted", max_line_length = 200 }
-- M8: request facts for the logs and rules.
for _, module in ipairs({ "geo", "http_fingerprint", "tls_hello" }) do
    files["lua/cdn/" .. module .. ".lua"] = { globals = { "ngx" } }
end
for _, spec in ipairs({ "geo", "logger", "tls_hello" }) do
    files["test/unit/" .. spec .. "_spec.lua"] = { std = "luajit+busted", globals = { "ngx" } }
end
