systemctl is-active cdn-s8-master-api cdn-s8-master-task cdn-s8-license-api
for h in admin user; do curl -s -m 8 -o /dev/null -w "$h %{http_code}/%{ssl_verify_result}\n" --resolve $h.47-236-66-47.sslip.io:443:127.0.0.1 https://$h.47-236-66-47.sslip.io/$([ $h = admin ] && echo admin/); done
echo --- why the master refused to start
journalctl -u cdn-s8-master-api --since "-10min" --no-pager | grep -viE "password|secret|token|dsn|key" | grep -iE "listen|address|bind|invalid|fatal|panic|require|portal|失败|监听" | tail -6 | cut -c1-260
