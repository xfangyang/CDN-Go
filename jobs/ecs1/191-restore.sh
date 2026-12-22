S=/opt/cdn-go-s8; D=$S/portal-tls; CONF=$S/master-configs/fixture.yaml
echo "--- error before restore"
journalctl -u cdn-s8-master-api --since "-3min" --no-pager -o cat | grep -iE "^(Error|panic)|level=(error|fatal)|\bERROR\b|failed|cannot|must|invalid" | grep -viE "password|secret|token|dsn" | sort | uniq -c | head -8 | cut -c1-240
cp -a $D.bak-front/fullchain.pem $D/fullchain.pem && cp -a $D.bak-front/privkey.pem $D/privkey.pem
cp -a $CONF.bak-front $CONF
ls -l $D | awk '{print $1,$3,$9}'
systemctl reset-failed cdn-s8-master-api cdn-s8-master-task 2>/dev/null
systemctl restart cdn-s8-master-api cdn-s8-master-task
sleep 25
systemctl is-active cdn-s8-master-api cdn-s8-master-task
for h in admin user; do curl -s -m 8 -o /dev/null -w "$h %{http_code}/%{ssl_verify_result}\n" --resolve $h.47-236-66-47.sslip.io:443:127.0.0.1 https://$h.47-236-66-47.sslip.io/$([ $h = admin ] && echo admin/); done
