#!/bin/sh
# owner approved: finish the purge on ecs5 with the fixed installer served by the rehearsal master
set -u
umask 077
d=/root/cdn-bootstrap
curl -fsS --noproxy '*' -m 30 --cacert $d/communication-ca.pem -o /root/cdn-uninstall.sh https://172.31.192.5:18443/agent/install.sh || { echo "installer download failed"; exit 1; }
grep -c "def empty_directory" /root/cdn-uninstall.sh
rc=0; sh /root/cdn-uninstall.sh --uninstall --purge-data > /root/uninstall.log 2>&1 || rc=$?
echo "purge rc=$rc"
grep -E "^CACHE_CONTENTS" /root/uninstall.log
grep -vE "^(DATA|DEPLOYMENT|DIRECTORY|CACHE_CONTENTS) " /root/uninstall.log | tail -6 | cut -c1-200
echo "left: opt=$(find /opt/cdn-go 2>/dev/null | wc -l) cache=$(ls -d /var/cache/cdn-go* 2>/dev/null | wc -l) log=$(ls -A /var/log/cdn-go 2>/dev/null | wc -l) units=$(ls /etc/systemd/system/cdn-{agent,edge,filebeat}.service /etc/logrotate.d/cdn-go 2>/dev/null | wc -l)"
ls -d /opt/cdn-go /var/log/cdn-go 2>/dev/null
ss -ltn | grep -E ':(80|443)\b' || echo "80/443 free"
echo "relay: $(systemctl is-active cdn-relay)"
echo PURGE_DONE
