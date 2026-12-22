# deploy: access, WAF and port access logs with downloads (M8-04/05)
export HOME=/root
cat > /root/deploy-250.sh <<'REL'
set -u
export HOME=/root GOGC=50
. /etc/profile.d/cdn-go.sh
S=/opt/cdn-go-s8
cd /opt/cdn-go-src && git pull -q; git log --oneline -2
cp -p $S/bin/cdn-master $S/bin/cdn-master.prev
sh scripts/s8/rebuild-master.sh
rc=$?
sleep 20
check() { curl -s -m 10 -o /dev/null -w "%{http_code}" --resolve $1:443:127.0.0.1 https://$1$2; }
a=$(check admin.47-236-66-47.sslip.io /admin/); u=$(check user.47-236-66-47.sslip.io /)
echo "rc=$rc admin=$a user=$u"
if [ "$rc" != 0 ] || [ "$a $u" != "200 200" ] || ! systemctl -q is-active cdn-s8-master-api cdn-s8-master-task; then
  cp -p $S/bin/cdn-master.prev $S/bin/cdn-master
  systemctl reset-failed cdn-s8-master-api cdn-s8-master-task 2>/dev/null
  systemctl restart cdn-s8-master-api cdn-s8-master-task; sleep 20
  echo "ROLLBACK admin=$(check admin.47-236-66-47.sslip.io /admin/)"
else echo DEPLOY_DONE; fi
echo DEPLOY_END
REL
: > /root/deploy-250.out
nohup sh /root/deploy-250.sh > /root/deploy-250.out 2>&1 &
sleep 2
for i in $(seq 1 120); do grep -q DEPLOY_END /root/deploy-250.out && break; pgrep -f deploy-250.sh >/dev/null || break; sleep 10; done
tail -n 8 /root/deploy-250.out | cut -c1-200
# Both master processes must see the same download directory (beside storage.root_dir).
grep -h '^ExecStart\|^WorkingDirectory' /etc/systemd/system/cdn-s8-master-api.service /etc/systemd/system/cdn-s8-master-task.service
grep -rh 'root_dir' /opt/cdn-go-s8/ --include=storage.yaml 2>/dev/null
