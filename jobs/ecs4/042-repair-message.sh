#!/bin/sh
# verify after deploy: repair an already configured node (same versions) and read the closing message
set -u
umask 077
d=/root/cdn-bootstrap
curl -fsS --noproxy '*' -m 60 --cacert $d/communication-ca.pem -o /root/cdn-repair.sh https://172.31.192.5:18443/agent/install.sh || { echo "installer download failed"; exit 1; }
mask() { sed -E 's/[A-Za-z0-9_+=-]{40,}/<masked>/g' | cut -c1-200; }
rc=0; sh /root/cdn-repair.sh --repair > /root/repair.log 2>&1 || rc=$?
echo "repair rc=$rc"
tail -6 /root/repair.log | mask
sleep 5
for u in cdn-agent cdn-edge cdn-filebeat; do printf '%s=%s ' "$u" "$(systemctl is-active $u)"; done; echo
for h in demo.pulsescdn.com auto-test.pulsescdn.com; do curl -s -o /dev/null -m 10 -w "$h %{http_code}\n" -H "Host: $h" http://127.0.0.1/; done
exit $rc
