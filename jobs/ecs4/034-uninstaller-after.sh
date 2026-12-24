#!/bin/sh
# read-only: fingerprint of the installed uninstall program and agent version
/opt/cdn-go/agent/bin/cdn-agent --version | head -1
sha256sum /opt/cdn-go/agent/bin/uninstall.sh | cut -c1-16
stat -c "%a %U" /opt/cdn-go/agent/bin/uninstall.sh
for u in cdn-agent cdn-edge cdn-filebeat; do printf "%s=%s " "$u" "$(systemctl is-active $u)"; done; echo
journalctl -u cdn-agent --since "-15 min" --no-pager | grep -cE "NODE_DEPLOYMENT|NODE_OWNERSHIP" | sed "s/^/uninstaller errors: /"
echo DONE
