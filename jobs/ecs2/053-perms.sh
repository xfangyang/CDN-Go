# 只读：权限与证书加载路径（只看属性，不读密钥内容）。
stat -c '%a %U:%G %n' /var /var/log /var/log/cdn-go /var/log/cdn-go/* /opt/cdn-go /opt/cdn-go/edge /var/cache /var/cache/cdn-go 2>&1
echo "--- boot time perms"; ls -ld /var/log; journalctl -b -u cdn-agent --no-pager | grep -iE 'unsafe|writable|ancestor|chmod|permission' | head -5 | cut -c1-240
echo "--- nginx conf ssl/log"
grep -n -E 'ssl_certificate|ssl_|error_log|access_log|lua_shared|by_lua' /opt/cdn-go/edge/conf/nginx.conf | head -25 | cut -c1-200
ls /opt/cdn-go/edge/conf/ /opt/cdn-go/edge 2>/dev/null | head -30
echo "--- certs stat"; find /opt/cdn-go -name '*.pem' -o -name '*.crt' -o -name '*.key' 2>/dev/null | head -5 | xargs -r stat -c '%a %U:%G %n'
echo "--- tls time"
for i in 1 2 3; do curl -sS -m 6 -k -o /dev/null -w "code=%{http_code} t=%{time_total}\n" --resolve awm.pulsescdn.com:443:127.0.0.1 https://awm.pulsescdn.com/ 2>&1 | tail -1; done
echo "--- agent->edge sockets"; ss -xlp 2>/dev/null | grep -i cdn | head -5 | cut -c1-160
echo "--- done"
