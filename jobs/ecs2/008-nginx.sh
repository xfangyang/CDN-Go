ls /opt/cdn-go /opt/cdn-go/edge 2>/dev/null | head -20
find /opt/cdn-go -name 'nginx.conf' -o -name 'openresty' -type f 2>/dev/null | head
for d in /opt/cdn-go/edge/*/ ; do echo "== $d"; ls $d | head; done 2>/dev/null | head -30
journalctl -u cdn-agent --no-pager -n 40 -o cat | grep -vi "token\|secret" | cut -c1-400 | tail -n 25
