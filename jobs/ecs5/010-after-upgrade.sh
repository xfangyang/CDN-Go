#!/bin/sh
# read-only: agent version, services and confirmed component record after the upgrade
a=/opt/cdn-go/agent
"$a/bin/cdn-agent" --version 2>&1 | head -1
for u in cdn-agent cdn-edge cdn-filebeat; do printf '%s=%s ' "$u" "$(systemctl is-active $u)"; done; echo
python3 -I -c 'import json;print(sorted((r["component"],r["version"]) for r in json.load(open("/opt/cdn-go/agent/install/components.json"))))'
journalctl -u cdn-agent --since "-12 min" --no-pager 2>/dev/null | grep -iE "upgrade|error|fail" | tail -6 | sed -E 's/.*cdn-agent\[[0-9]+\]: //' | cut -c1-200 | sed -E 's/[A-Za-z0-9_+=-]{32,}/<masked>/g'
echo CHECK_DONE
