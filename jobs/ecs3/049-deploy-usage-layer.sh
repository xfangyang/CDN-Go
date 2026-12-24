#!/bin/sh
# owner approved 2026-12-24: deploy main (63a35ff9, usage layer and repair message) to the test master; licence centre untouched
set -eu
export HOME=/root NODE_OPTIONS=--max-old-space-size=4096
. /etc/profile.d/cdn-go.sh
cd /opt/cdn-go-src
git fetch -q origin && git merge -q --ff-only 63a35ff9 && git log --oneline -1
state=/opt/cdn-go-s8
cp -p "$state/bin/cdn-master" "$state/bin/cdn-master.prev"
start=$(date +%s); rc=0
timeout 45m systemd-run --scope -q -p MemoryMax=9G -p MemorySwapMax=512M sh scripts/s8/rebuild-master.sh > /root/job.log 2>&1 || rc=$?
tail -8 /root/job.log | sed -E 's/[A-Za-z0-9_+=-]{32,}/<masked>/g' | cut -c1-200
echo "build rc=$rc minutes=$(( ($(date +%s) - start) / 60 ))"
[ $rc -eq 0 ] || exit $rc
i=0
until curl -fsS --noproxy '*' -o /dev/null --cacert "$state/master-tls/test-only-ca.pem" --resolve admin.8-219-112-231.sslip.io:443:127.0.0.1 https://admin.8-219-112-231.sslip.io/api/admin/v1/captcha 2>/dev/null; do
  i=$((i + 1)); [ "$i" -lt 60 ] || { echo "master did not come back"; exit 1; }; sleep 2
done
sleep 10
systemctl is-active cdn-s8-master-api cdn-s8-master-task | tr '\n' ' '; echo
journalctl -u cdn-s8-master-api -u cdn-s8-master-task --since "-2 min" --no-pager | grep -ciE "panic|level=error" | sed 's/^/error lines: /'
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -Atc "select 'minutes', count(*), 'second_layer', count(*) filter (where second_layer), 'bytes', coalesce(sum(bytes_out),0) from cdn_usage_minute where resource_type='site'"
echo DEPLOY_DONE
