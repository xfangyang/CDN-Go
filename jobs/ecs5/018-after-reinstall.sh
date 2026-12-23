#!/bin/sh
# read-only: state of the freshly reinstalled node
/opt/cdn-go/agent/bin/cdn-agent --version | head -1
for u in cdn-agent cdn-edge cdn-filebeat; do printf '%s=%s/%s ' "$u" "$(systemctl is-active $u)" "$(systemctl is-enabled $u)"; done; echo
python3 -I -c 'import json;print(sorted((r["component"],r["version"]) for r in json.load(open("/opt/cdn-go/agent/install/components.json"))))'
python3 -I -c 'import json;j=json.load(open("/opt/cdn-go/agent/install/ownership.json"));print("journal",j.get("phase"),len(j["files"]),"files")'
ls -ld /var/cache/cdn-go /var/cache/cdn-go-data /var/log/cdn-go | awk '{print $1,$3,$4,$NF}'
curl -sk -o /dev/null -w "local https code=%{http_code}\n" --resolve demo.pulsescdn.com:443:127.0.0.1 https://demo.pulsescdn.com/
journalctl -u cdn-agent --since "-10 min" --no-pager | grep -ciE "error|fail" | sed 's/^/agent error lines: /'
journalctl -u cdn-agent --since "-3 min" --no-pager | grep -iE "error|fail" | tail -3 | sed -E 's/.*cdn-agent\[[0-9]+\]: //; s/[A-Za-z0-9_+=-]{32,}/<masked>/g' | cut -c1-200
echo DONE
