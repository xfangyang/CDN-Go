#!/bin/sh
# owner approved 2026-12-24: replace the TEST ONLY release key, re-sign node and monitor packages, restart the master
set -eu
export HOME=/root
. /etc/profile.d/cdn-go.sh
cd /opt/cdn-go-src && git log --oneline -1
state=/opt/cdn-go-s8
umask 077
work=$(mktemp -d)
CGO_ENABLED=0 go -C backend build -trimpath -o "$work/s8release" ./tools/s8release
fp() { openssl pkey -pubin -in "$1" -outform DER | sha256sum | cut -c1-16; }
echo "old public key $(fp "$state/node-artifacts/release-public.pem")"
grep -h '^CDN_MASTER_RELEASE_PUBLIC_KEY_FILE=' "$state/cdn-s8-master-api.env" | sed 's/^/master reads: /'
stamp=$(date +%Y%m%d%H%M)
mv "$state/release-signing.pem" "$state/release-signing.pem.prev-$stamp"
if ! "$work/s8release" -rekey -root "$state/node-artifacts" -key "$state/release-signing.pem"; then
  mv "$state/release-signing.pem.prev-$stamp" "$state/release-signing.pem"; echo "rekey failed, key restored"; exit 1
fi
if [ -d "$state/monitor-artifacts" ]; then
  mv "$state/monitor-artifacts" "$state/monitor-artifacts.prev-$stamp"
  for v in $(ls "$state/monitor-artifacts.prev-$stamp" | grep -E '^[0-9]' | sort -V); do
    "$work/s8release" -monitor "$state/monitor-artifacts.prev-$stamp/$v/cdn-monitor-linux-amd64" -monitor-root "$state/monitor-artifacts" -version "$v" -key "$state/release-signing.pem"
  done
fi
cp "$state/node-artifacts/release-public.pem" "$state/node-bootstrap/release-public.pem"
rm -rf "$work"
echo "new public key $(fp "$state/node-artifacts/release-public.pem")"
cat "$state/node-artifacts/release-public.pem"
systemctl restart cdn-s8-master-api cdn-s8-master-task
i=0
until curl -fsS --noproxy '*' -o /dev/null --cacert "$state/master-tls/test-only-ca.pem" --resolve admin.8-219-112-231.sslip.io:443:127.0.0.1 https://admin.8-219-112-231.sslip.io/api/admin/v1/captcha 2>/dev/null; do
  i=$((i + 1)); [ "$i" -lt 60 ] || { echo "master did not come back"; journalctl -u cdn-s8-master-api -n 20 --no-pager | sed -E 's/[A-Za-z0-9_+=-]{32,}/<masked>/g'; exit 1; }; sleep 2
done
systemctl is-active cdn-s8-master-api cdn-s8-master-task | tr '\n' ' '; echo
echo ROTATE_MASTER_DONE
