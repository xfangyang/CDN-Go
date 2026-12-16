ls -ld /opt/cdn-go/edge/acme; ls -la /opt/cdn-go/edge/acme 2>&1 | head
echo "-- local probe"; mkdir -p /opt/cdn-go/edge/acme/.well-known/acme-challenge 2>/dev/null
grep -rn "acme" /opt/cdn-go/agent/bundles/6/conf/sites/*.conf /opt/cdn-go/agent/bundles/6/conf/default-http.conf 2>/dev/null | head -6 | cut -c1-240
curl -s -m 8 -i -H "Host: awm.pulsescdn.com" http://127.0.0.1/.well-known/acme-challenge/probe | head -8
echo "-- error log"; grep -i "acme" /var/log/cdn-go/error.log | tail -4 | cut -c1-300
journalctl -u cdn-agent --since "-40min" --no-pager | grep -i "acme\|token" | tail -5 | cut -c1-250
