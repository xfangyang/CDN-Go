systemctl is-active cdn-s9-origin cdn-s9-origin-b
ss -ltnp | grep -E ':808[0-9]' | sed 's/users:.*//'
curl -sS -m 5 -o /dev/null -w "local code=%{http_code}\n" http://127.0.0.1:8081/ 2>&1 | tail -1
curl -sS -m 5 -o /dev/null -w "public-ip code=%{http_code}\n" http://47.237.111.116:8081/ 2>&1 | tail -1
iptables -S 2>/dev/null | head -5; ufw status 2>/dev/null | head -3
journalctl -u cdn-s9-origin --no-pager -n 4 | cut -c1-200
echo done
