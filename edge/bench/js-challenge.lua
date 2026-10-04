-- M0-11B prototype only: every request receives HTML/JS; no production CC verdict.
-- Equivalent load shape: 5 s / 999999999 challenges, never an automatic ban.
-- No pass-cookie branch: wrk must receive the challenge on every request.
local request_id = ngx.var.request_id
ngx.status = 200
ngx.header.content_type = "text/html; charset=utf-8"
ngx.header.cache_control = "no-store"
ngx.print("<!doctype html><meta charset=utf-8><title>CDN benchmark challenge</title>",
    "<p>Benchmark challenge</p><script>",
    "document.cookie='cdn_bench_challenge=", request_id, "; Path=/; SameSite=Lax';",
    "location.replace('/');</script>")
