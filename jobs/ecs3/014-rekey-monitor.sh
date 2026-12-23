#!/bin/sh
# replace the TEST ONLY release key, publish the monitor package, restart the master (owner approved)
set -eu
export HOME=/root
. /etc/profile.d/cdn-go.sh
cd /opt/cdn-go-src && git pull -q && git log --oneline -1
state=/opt/cdn-go-s8
umask 077
work=$(mktemp -d)
CGO_ENABLED=0 go -C backend build -trimpath -o "$work/s8release" ./tools/s8release
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C monitor build -trimpath -ldflags="-s -w -X main.version=0.8.0" -o "$work/cdn-monitor" ./cmd/cdn-monitor
echo built
"$work/s8release" -rekey -root "$state/node-artifacts" -key "$state/release-signing.pem"
"$work/s8release" -monitor "$work/cdn-monitor" -monitor-root "$state/monitor-artifacts" -version 0.8.0 -key "$state/release-signing.pem"
cp "$state/node-artifacts/release-public.pem" "$state/node-bootstrap/release-public.pem"
for unit in cdn-s8-master-api cdn-s8-master-task; do
  echo "CDN_MASTER_MONITOR_ARTIFACT_CATALOG_FILE=$state/monitor-artifacts/catalog.json" >> "$state/$unit.env"
done
rm -rf "$work"
systemctl restart cdn-s8-master-api cdn-s8-master-task
i=0
until curl -fsS --noproxy '*' -o /dev/null --cacert "$state/master-tls/test-only-ca.pem" --resolve admin.8-219-112-231.sslip.io:443:127.0.0.1 https://admin.8-219-112-231.sslip.io/api/admin/v1/captcha; do
  i=$((i + 1)); [ "$i" -lt 60 ] || { echo "master did not come back"; journalctl -u cdn-s8-master-api -n 20 --no-pager | sed -E 's/[A-Za-z0-9_+=-]{32,}/<masked>/g'; exit 1; }; sleep 2
done
systemctl is-active cdn-s8-master-api cdn-s8-master-task | tr '\n' ' '; echo
ls -l "$state/release-signing.pem" | awk '{print "key file mode", $1}'
ip=$(ip -4 route get 100.100.100.200 | sed -n 's/.* src \([0-9.]*\).*/\1/p')
curl -sS --noproxy '*' --cacert "$state/node-bootstrap/communication-ca.pem" -o /dev/null -w "monitor install script code=%{http_code}\n" "https://$ip:18443/monitor/install.sh"
echo REKEY_DONE
