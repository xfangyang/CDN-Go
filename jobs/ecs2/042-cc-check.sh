journalctl -u cdn-agent --no-pager --since "-30min" | cut -c1-220 | tail -8
ls /opt/cdn-go/agent/bundles; readlink /opt/cdn-go/edge/current
C=/opt/cdn-go/edge/current/conf/nginx.conf; grep -n 'firewall' $C | head -3
echo "== plain request"
curl -sk -m 8 -i --resolve awm.pulsescdn.com:443:127.0.0.1 https://awm.pulsescdn.com/ | head -25 | cut -c1-200
echo "== http"
curl -s -m 8 -i -H 'Host: awm.pulsescdn.com' http://127.0.0.1/ | head -12 | cut -c1-200
echo "== error log"; tail -n 15 /opt/cdn-go/edge/current/logs/error.log 2>/dev/null | cut -c1-250 || find /opt/cdn-go/edge -name error.log | head
