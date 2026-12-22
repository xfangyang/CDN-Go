# test WAF subscription document served by our own test origin; blocks only a test path
cat > /opt/s9-origin/waf-rules.json <<'J'
{"version":1,"rules":[{"id":"sub-test-1","name":"验收-订阅拦截","enable":true,"action":"protect","action_config":{"status":403},"matcher_groups":[{"matcher":[{"field":"path","op":"prefix","value":"/waf-sub-test"}]}]}]}
J
chmod 0644 /opt/s9-origin/waf-rules.json
curl -s -m 8 -o /dev/null -w "via public ip: %{http_code} bytes=%{size_download}\n" http://47.236.66.47:8081/waf-rules.json
