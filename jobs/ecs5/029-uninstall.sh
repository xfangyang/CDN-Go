#!/bin/sh
# owner approved 2026-12-24: purge the node program and its data on ecs5 (node 4, already disabled), then report what is left
set -u
umask 077
a=/opt/cdn-go/agent
d=/root/cdn-bootstrap
echo "before: $(for u in cdn-agent cdn-edge cdn-filebeat; do printf '%s=%s ' "$u" "$(systemctl is-active $u)"; done) agent $($a/bin/cdn-agent --version 2>/dev/null | head -1)"
# the next installation trusts what this node trusts now (public key and CA only)
for pair in "$a/conf/release-public.pem $d/release-public.pem" "$a/conf/communication-ca.pem $d/communication-ca.pem"; do
  set -- $pair
  if cmp -s "$1" "$2"; then echo "bootstrap matches: $(basename "$2")"; else cp -p "$2" "$2.prev" 2>/dev/null; cp "$1" "$2"; chmod 600 "$2"; echo "bootstrap updated: $(basename "$2")"; fi
done
echo "uninstaller: $(sha256sum $a/bin/uninstall.sh | cut -c1-12) empty_directory=$(grep -c "def empty_directory" $a/bin/uninstall.sh)"
rc=0; "$a/bin/uninstall.sh" --purge-data > /root/uninstall.log 2>&1 || rc=$?
echo "uninstall rc=$rc"
awk '{print $1}' /root/uninstall.log | sort | uniq -c | head -12
grep -vE "^(DATA|DEPLOYMENT|DIRECTORY|CACHE_CONTENTS) " /root/uninstall.log | tail -8 | cut -c1-200 | sed -E 's/[A-Za-z0-9_+=-]{40,}/<masked>/g'
echo "left: opt=$(find /opt/cdn-go 2>/dev/null | wc -l) cache=$(ls -d /var/cache/cdn-go* 2>/dev/null | wc -l) log=$(ls -A /var/log/cdn-go 2>/dev/null | wc -l) units=$(ls /etc/systemd/system/cdn-agent.service /etc/systemd/system/cdn-edge.service /etc/systemd/system/cdn-filebeat.service 2>/dev/null | wc -l)"
ss -ltn | grep -E ':(80|443)\b' || echo "80/443 free"
ls -l $d | awk 'NR>1{print $1, $NF}'
echo "relay: $(systemctl is-active cdn-relay)"
[ $rc -eq 0 ] || exit $rc
echo UNINSTALL_DONE
