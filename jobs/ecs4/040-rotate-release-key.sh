#!/bin/sh
# owner approved 2026-12-24: move this node to the new TEST ONLY release public key
set -u
umask 077
d=/root/cdn-bootstrap; a=/opt/cdn-go/agent
curl -fsS --noproxy '*' -m 60 --cacert $d/communication-ca.pem -o /root/cdn-rotate.sh https://172.31.192.5:18443/agent/install.sh || { echo "installer download failed"; exit 1; }
fp() { openssl pkey -pubin -in "$1" -outform DER | sha256sum | cut -c1-16; }
sums() { sha256sum $a/conf/release-public.pem $a/install/components.json | cut -c1-12 | tr '\n' ' '; }
mask() { sed -E 's/[A-Za-z0-9_+=-]{40,}/<masked>/g' | cut -c1-200; }
echo "node key before: $(fp $a/conf/release-public.pem)"
before=$(sums)
rc=0; sh /root/cdn-rotate.sh --rotate-release-key --release-public-key $d/release-public.pem > /root/rotate-old.log 2>&1 || rc=$?
echo "old key attempt rc=$rc files $([ "$(sums)" = "$before" ] && echo unchanged || echo CHANGED)"
tail -3 /root/rotate-old.log | mask
cp -p $d/release-public.pem $d/release-public.pem.old
cat > $d/release-public.pem <<'KEY'
-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEAFL4hFEwSrzDxdaAjl4e/Nqr7Ek3Y0Y0ewXY7MfeZY48=
-----END PUBLIC KEY-----
KEY
chmod 600 $d/release-public.pem
echo "delivered key: $(fp $d/release-public.pem)"
rc=0; sh /root/cdn-rotate.sh --rotate-release-key --release-public-key $d/release-public.pem > /root/rotate.log 2>&1 || rc=$?
echo "rotate rc=$rc"
tail -6 /root/rotate.log | mask
echo "node key after: $(fp $a/conf/release-public.pem)"
rc=0; sh /root/cdn-rotate.sh --repair > /root/repair.log 2>&1 || rc=$?
echo "repair rc=$rc"
tail -4 /root/repair.log | mask
sleep 5
for u in cdn-agent cdn-edge cdn-filebeat; do printf '%s=%s ' "$u" "$(systemctl is-active $u)"; done; echo
curl -s -o /dev/null -m 10 -w "local site %{http_code}\n" -H "Host: demo.pulsescdn.com" http://127.0.0.1/
[ $rc -eq 0 ] || exit $rc
echo NODE_KEY_DONE
