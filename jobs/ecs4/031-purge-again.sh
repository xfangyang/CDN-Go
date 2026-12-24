#!/bin/sh
# owner approved: finish the purge on ecs4 with the current installer served by the rehearsal master
set -u
umask 077
d=/root/cdn-bootstrap
echo "before:"; ls -ld /var/log /var/log/cdn-go /var/cache/cdn-go /var/cache/cdn-go-data 2>/dev/null | awk '{print $1,$2,$3,$4,$NF}'
ls -l /var/log/cdn-go 2>/dev/null | awk 'NR>1{print $1,$2,$3,$4,$5,$NF}'
curl -fsS --noproxy '*' -m 30 --cacert $d/communication-ca.pem -o /root/cdn-uninstall.sh https://172.31.192.5:18443/agent/install.sh || { echo "installer download failed"; exit 1; }
echo "fixed installer: $(grep -c 'def empty_directory' /root/cdn-uninstall.sh)"
rc=0; sh /root/cdn-uninstall.sh --uninstall --purge-data > /root/uninstall.log 2>&1 || rc=$?
echo "purge rc=$rc"
grep -E "^CACHE_CONTENTS" /root/uninstall.log
grep -vE "^(DATA|DEPLOYMENT|DIRECTORY|CACHE_CONTENTS) " /root/uninstall.log | tail -10 | cut -c1-200
echo "left: opt=$(find /opt/cdn-go 2>/dev/null | wc -l) cache=$(ls -d /var/cache/cdn-go* 2>/dev/null | wc -l) log=$(ls -A /var/log/cdn-go 2>/dev/null | wc -l) units=$(ls /etc/systemd/system/cdn-agent.service /etc/systemd/system/cdn-edge.service /etc/systemd/system/cdn-filebeat.service /etc/logrotate.d/cdn-go 2>/dev/null | wc -l)"
ss -ltn | grep -E ':(80|443)\b' || echo "80/443 free"
rm -f /root/cdn-uninstall.sh
echo "relay: $(systemctl is-active cdn-relay)"
[ $rc -eq 0 ] || exit $rc
echo PURGE_DONE
