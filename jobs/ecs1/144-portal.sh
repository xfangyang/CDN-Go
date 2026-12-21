curl -sSk -m 8 -o /dev/null -w "local admin code=%{http_code}\n" --resolve admin.47-237-111-116.sslip.io:443:127.0.0.1 https://admin.47-237-111-116.sslip.io/admin/ 2>&1 | tail -1
curl -sSk -m 8 -o /dev/null -w "public admin code=%{http_code}\n" https://admin.47-237-111-116.sslip.io/admin/ 2>&1 | tail -1
journalctl -u cdn-s8-master-api --no-pager -n 25 | cut -c1-230
ss -ltnp | grep -E ':443 ' | sed 's/users:/ /' | cut -c1-120
echo done
