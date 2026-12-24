#!/bin/sh
# read-only: the reinstalled node, its runtime package and slice module
/opt/cdn-go/agent/bin/cdn-agent --version | head -1
for u in cdn-agent cdn-edge cdn-filebeat; do printf '%s=%s/%s ' "$u" "$(systemctl is-active $u)" "$(systemctl is-enabled $u)"; done; echo
python3 -I -c 'import json;print(sorted((r["component"],r["version"]) for r in json.load(open("/opt/cdn-go/agent/install/components.json"))))'
n=$(tr '\0' '\n' < /proc/$(pgrep -o -f "nginx: master")/cmdline | head -1); n=$(readlink /proc/$(pgrep -o -f "nginx: master")/exe)
echo "nginx: $n"
"$n" -V 2>&1 | head -1
echo "slice module: $("$n" -V 2>&1 | grep -c http_slice_module)"
curl -sk -o /dev/null -w "local https code=%{http_code}\n" --resolve demo.pulsescdn.com:443:127.0.0.1 https://demo.pulsescdn.com/
echo DONE
