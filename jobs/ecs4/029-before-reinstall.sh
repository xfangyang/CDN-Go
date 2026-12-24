#!/bin/sh
# read-only: what runs on this node besides the node program, and whether the install trust files are here
/opt/cdn-go/agent/bin/cdn-agent --version 2>/dev/null | head -1
for u in cdn-agent cdn-edge cdn-filebeat; do printf '%s=%s ' "$u" "$(systemctl is-active $u)"; done; echo
echo "cdn units: $(systemctl list-unit-files --no-legend 2>/dev/null | awk '{print $1}' | grep -i cdn | tr '\n' ' ')"
echo "/opt: $(ls /opt | tr '\n' ' ')"; echo "/opt/cdn-go: $(ls /opt/cdn-go 2>/dev/null | tr '\n' ' ')"
echo "containers: $(command -v docker >/dev/null && docker ps --format '{{.Names}}' | tr '\n' ' ' || echo no-docker)"
a=/opt/cdn-go/agent; d=/root/cdn-bootstrap
ls -l $d 2>/dev/null | awk 'NR>1{print $1, $NF}' || echo "no bootstrap dir"
for n in release-public.pem communication-ca.pem; do cmp -s "$a/conf/$n" "$d/$n" && echo "bootstrap matches: $n" || echo "bootstrap differs or missing: $n"; done
echo "relay: $(systemctl is-active cdn-relay)"
echo DONE
