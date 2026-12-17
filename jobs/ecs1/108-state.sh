sleep 15; tail -2 /root/rebuild.out | cut -c1-250; systemctl is-active cdn-s8-master-api cdn-s8-master-task
curl -sk -m 8 --resolve $(grep -o 'admin[^ "]*' /opt/cdn-go-s8/admin-login.txt 2>/dev/null | head -0)localhost:443:127.0.0.1 -o /dev/null -w '' https://localhost/ 2>/dev/null
grep -rl 'ccCookieDomain\|site-cc-group' /opt/cdn-go-src/backend/app/admin/service/cmd/server/assets 2>/dev/null | head -2
