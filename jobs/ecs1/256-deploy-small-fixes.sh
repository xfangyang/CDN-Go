# deploy: site list width, batch add by name, Chinese names, page styles (master only)
export HOME=/root
cat > /root/deploy-256.sh <<'REL'
set -u
export HOME=/root GOGC=50
. /etc/profile.d/cdn-go.sh
S=/opt/cdn-go-s8
cd /opt/cdn-go-src && git pull -q; git log --oneline -1
df -h / | tail -1
check() { curl -s -m 10 -o /dev/null -w "%{http_code}" --resolve $1:443:127.0.0.1 https://$1$2; }
A=admin.47-236-66-47.sslip.io U=user.47-236-66-47.sslip.io L=license.47-236-66-47.sslip.io
cp -p $S/bin/cdn-master $S/bin/cdn-master.prev
sh scripts/s8/rebuild-master.sh
rc=$?
sleep 20
a=$(check $A /admin/); u=$(check $U /)
echo "master rc=$rc admin=$a user=$u"
if [ "$rc" != 0 ] || [ "$a $u" != "200 200" ] || ! systemctl -q is-active cdn-s8-master-api cdn-s8-master-task; then
  cp -p $S/bin/cdn-master.prev $S/bin/cdn-master
  systemctl reset-failed cdn-s8-master-api cdn-s8-master-task 2>/dev/null
  systemctl restart cdn-s8-master-api cdn-s8-master-task; sleep 20
  echo "ROLLBACK_MASTER admin=$(check $A /admin/)"; echo DEPLOY_END; exit 1
fi
echo DEPLOY_DONE
echo DEPLOY_END
REL
: > /root/deploy-256.out
nohup sh /root/deploy-256.sh > /root/deploy-256.out 2>&1 &
sleep 2
for i in $(seq 1 150); do grep -q DEPLOY_END /root/deploy-256.out && break; pgrep -f deploy-256.sh >/dev/null || break; sleep 10; done
grep -E 'master rc=|ROLLBACK|DEPLOY_|frontend build failed' /root/deploy-256.out
tail -n 6 /root/deploy-256.out | cut -c1-200
