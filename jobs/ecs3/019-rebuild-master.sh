#!/bin/sh
# rebuild the new master from main and restart it (DNS weight fix)
export HOME=/root NODE_OPTIONS=--max-old-space-size=4096
. /etc/profile.d/cdn-go.sh
cd /opt/cdn-go-src && git pull -q && git log --oneline -1
rc=0; sh scripts/s8/rebuild-master.sh > /root/job.log 2>&1 || rc=$?
tail -8 /root/job.log | sed -E 's/[A-Za-z0-9_+=-]{32,}/<masked>/g'
[ $rc -eq 0 ] || exit $rc
sleep 20
systemctl is-active cdn-s8-master-api cdn-s8-master-task | tr '\n' ' '; echo
curl -sS --noproxy '*' --cacert /opt/cdn-go-s8/master-tls/test-only-ca.pem --resolve admin.8-219-112-231.sslip.io:443:127.0.0.1 -o /dev/null -w "admin api code=%{http_code}\n" https://admin.8-219-112-231.sslip.io/api/admin/v1/captcha
echo REBUILD_DONE
