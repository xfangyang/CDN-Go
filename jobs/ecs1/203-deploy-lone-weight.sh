# Owner approved (2026-12-22): deploy the single-record weight fix; the app then writes the real DNS records.
export HOME=/root
cat > /root/deploy-203.sh <<'REL'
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
: > /root/deploy-203.out
nohup sh /root/deploy-203.sh > /root/deploy-203.out 2>&1 &
sleep 2
for i in $(seq 1 120); do grep -q DEPLOY_END /root/deploy-203.out && break; pgrep -f deploy-203.sh >/dev/null || break; sleep 10; done
tail -n 8 /root/deploy-203.out | cut -c1-200
