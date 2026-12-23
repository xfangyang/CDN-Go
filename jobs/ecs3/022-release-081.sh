#!/bin/sh
# publish node release 0.8.1 (new Agent build) and restart the master to load it
set -eu
export HOME=/root
. /etc/profile.d/cdn-go.sh
cd /opt/cdn-go-src && git pull -q && git log --oneline -1
state=/opt/cdn-go-s8
umask 077
work=$(mktemp -d)
CGO_ENABLED=0 go -C backend build -trimpath -o "$work/s8release" ./tools/s8release
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C agent build -tags=production -trimpath -ldflags="-s -w -X main.version=0.8.1" -o "$work/cdn-agent" ./cmd/cdn-agent
echo "built $("$work/cdn-agent" version 2>/dev/null)"
"$work/s8release" -root "$state/node-artifacts" -from 0.8.0 -version 0.8.1 -agent "$work/cdn-agent" -key "$state/release-signing.pem"
rm -rf "$work"
systemctl restart cdn-s8-master-api cdn-s8-master-task
i=0
until curl -fsS --noproxy '*' -o /dev/null --cacert "$state/master-tls/test-only-ca.pem" --resolve admin.8-219-112-231.sslip.io:443:127.0.0.1 https://admin.8-219-112-231.sslip.io/api/admin/v1/captcha 2>/dev/null; do
  i=$((i + 1)); [ "$i" -lt 60 ] || { echo "master did not come back"; exit 1; }; sleep 2
done
systemctl is-active cdn-s8-master-api cdn-s8-master-task | tr '\n' ' '; echo
# public values: signature of the 0.8.0 manifest and the release public key
python3 -c 'import json;print("SIG080", json.load(open("/opt/cdn-go-s8/node-artifacts/0.8.0/manifest.json"))["signature"])'
cat "$state/node-artifacts/release-public.pem"
echo RELEASE_DONE
