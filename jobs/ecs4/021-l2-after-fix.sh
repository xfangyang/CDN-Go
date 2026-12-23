#!/bin/sh
# read-only: agent version, applied L2 routing, trusted CA present, request headers through L2
/opt/cdn-go/agent/bin/cdn-agent --version | head -1
for u in cdn-agent cdn-edge cdn-filebeat; do printf '%s=%s ' "$u" "$(systemctl is-active $u)"; done; echo
ls -l /opt/cdn-go/edge/current
python3 -I - <<'PY'
import json, os
d = json.load(open(os.path.join(os.path.dirname(os.path.realpath("/opt/cdn-go/edge/current")), "config.json")))
print("node type", d["node"].get("type"), "trusted_ca_bytes", len(d["node"].get("l2_policy", {}).get("trusted_ca_pem", "")))
for s in d.get("sites", []):
    print("site", s["id"], "l2_config_id", repr(s.get("l2_config_id")), "https", s.get("https_ports"), "limit", s.get("package_connection_limit"))
PY
echo DONE
