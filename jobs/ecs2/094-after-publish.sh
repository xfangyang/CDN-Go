sleep 20
echo "bundles: $(ls -t /opt/cdn-go/agent/bundles | head -3 | tr '\n' ' ')"
echo "ngx.ssl preload lines in live init.lua: $(grep -c "ngx.ssl" /opt/cdn-go/edge/current/lua/cdn/init.lua)"
echo "TLSDBG lines in live tls_guard.lua: $(grep -c TLSDBG /opt/cdn-go/edge/current/lua/cdn/tls_guard.lua)"
echo "agent: $(systemctl is-active cdn-agent) edge: $(systemctl is-active cdn-edge)"
curl -sk -m 5 --resolve awm.pulsescdn.com:443:127.0.0.1 -o /dev/null -w "https status: %{http_code}\n" https://awm.pulsescdn.com/rate/final
grep -c "ngx.ssl\|tls_guard" /var/log/cdn-go/error.log | head -1
tail -3 /var/log/cdn-go/error.log | cut -c1-160
