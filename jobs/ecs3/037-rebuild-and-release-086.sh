#!/bin/sh
# rebuild the new master from main, then publish node release 0.8.6 with the slice-capable runtime
set -eu
export HOME=/root NODE_OPTIONS=--max-old-space-size=4096
. /etc/profile.d/cdn-go.sh
cd /opt/cdn-go-src && git pull -q && git log --oneline -1
start=$(date +%s); rc=0
timeout 45m systemd-run --scope -q -p MemoryMax=9G -p MemorySwapMax=512M sh scripts/s8/rebuild-master.sh > /root/job.log 2>&1 || rc=$?
tail -8 /root/job.log | sed -E 's/[A-Za-z0-9_+=-]{32,}/<masked>/g'
echo "build rc=$rc minutes=$(( ($(date +%s) - start) / 60 ))"
[ $rc -eq 0 ] || exit $rc

state=/opt/cdn-go-s8
umask 077
work=$(mktemp -d)
CGO_ENABLED=0 go -C backend build -trimpath -o "$work/s8release" ./tools/s8release
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C agent build -tags=production -trimpath -ldflags="-s -w -X main.version=0.8.6" -o "$work/cdn-agent" ./cmd/cdn-agent
echo "built $("$work/cdn-agent" version 2>/dev/null)"
"$work/s8release" -root "$state/node-artifacts" -from 0.8.5 -version 0.8.6 -agent "$work/cdn-agent" \
  -openresty "$PWD/dist/edge/cdn-openresty-1.31.1.1-cdn.2-linux-amd64.tar.gz" -key "$state/release-signing.pem"
rm -rf "$work"
ls "$state/node-artifacts/0.8.6"
systemctl restart cdn-s8-master-api cdn-s8-master-task
i=0
until curl -fsS --noproxy '*' -o /dev/null --cacert "$state/master-tls/test-only-ca.pem" --resolve admin.8-219-112-231.sslip.io:443:127.0.0.1 https://admin.8-219-112-231.sslip.io/api/admin/v1/captcha 2>/dev/null; do
  i=$((i + 1)); [ "$i" -lt 60 ] || { echo "master did not come back"; exit 1; }; sleep 2
done
systemctl is-active cdn-s8-master-api cdn-s8-master-task | tr '\n' ' '; echo
echo RELEASE_DONE
