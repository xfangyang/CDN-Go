S=/opt/cdn-go-s8; C=$S/master-configs
# the backup I left inside the config directory is read as config: move it out
[ "$(grep -c '"0\.0\.0\.0:443"' $C/fixture.yaml)" = "1" ] && echo "config is the original listener"
mkdir -p $S/backup && chmod 700 $S/backup
mv $C/fixture.yaml.bak-front $S/backup/master-fixture.before-front.yaml
ls $C
systemctl reset-failed cdn-s8-master-api cdn-s8-master-task 2>/dev/null
systemctl restart cdn-s8-master-api cdn-s8-master-task
sleep 25
systemctl is-active cdn-s8-master-api cdn-s8-master-task cdn-s8-license-api
for h in admin user; do curl -s -m 8 -o /dev/null -w "$h %{http_code}/%{ssl_verify_result}\n" --resolve $h.47-236-66-47.sslip.io:443:127.0.0.1 https://$h.47-236-66-47.sslip.io/$([ $h = admin ] && echo admin/); done
