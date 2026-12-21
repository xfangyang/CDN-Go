for t in 47.236.66.47:8082 47.236.66.47:8081 172.31.192.1:8082; do curl -sS -m 6 -o /dev/null -w "origin $t code=%{http_code}\n" http://$t/ 2>&1 | tail -1; done
echo "--- body"
curl -sS -m 8 -k --resolve awm.pulsescdn.com:443:127.0.0.1 https://awm.pulsescdn.com/ 2>&1 | head -c 400; echo
echo "--- upstream conf"
B=/opt/cdn-go/agent/bundles/14/runtime/conf
grep -rn -E 'server [0-9.]+:[0-9]+|upstream ' $B/*.conf $B/*/*.conf 2>/dev/null | head -6 | cut -c1-200
echo "--- error log last 6 non-stale"
tail -n 6 /var/log/cdn-go/error.log | cut -c1-260
echo "--- agent apply"
journalctl -u cdn-agent --since '-8 min' --no-pager | grep -v FIREWALL_CONTROL_HTTP_404 | tail -n 8 | cut -c1-220
echo done
