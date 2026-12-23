# deploy: review fixes and new login pages (M7) to master and licence centre
export HOME=/root
cat > /root/deploy-254.sh <<'REL'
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
echo MASTER_DONE
# web assets were prepared by rebuild-master above
if CGO_ENABLED=0 GOGC=20 GOFLAGS=-p=2 go -C backend build -tags=production -trimpath -ldflags="-s -w" -o $S/bin/cdn-license.new ./app/license/service/cmd/server; then
  cp -p $S/bin/cdn-license $S/bin/cdn-license.prev
  chmod 0700 $S/bin/cdn-license.new && mv $S/bin/cdn-license.new $S/bin/cdn-license
  systemctl restart cdn-s8-license-api; sleep 8
  h=$(check $L /healthz); r=$(check $L /); s=$(check $L /seller/login)
  echo "license healthz=$h root=$r seller=$s"
  if [ "$h $r $s" != "200 200 200" ] || ! systemctl -q is-active cdn-s8-license-api; then
    cp -p $S/bin/cdn-license.prev $S/bin/cdn-license
    systemctl reset-failed cdn-s8-license-api 2>/dev/null; systemctl restart cdn-s8-license-api
    echo ROLLBACK_LICENSE
  else echo DEPLOY_DONE; fi
else echo LICENSE_BUILD_FAILED; fi
echo DEPLOY_END
REL
: > /root/deploy-254.out
nohup sh /root/deploy-254.sh > /root/deploy-254.out 2>&1 &
sleep 2
for i in $(seq 1 150); do grep -q DEPLOY_END /root/deploy-254.out && break; pgrep -f deploy-254.sh >/dev/null || break; sleep 10; done
grep -E 'master rc=|MASTER_DONE|ROLLBACK|license healthz|DEPLOY_|LICENSE_BUILD|frontend build failed' /root/deploy-254.out
tail -n 6 /root/deploy-254.out | cut -c1-200
