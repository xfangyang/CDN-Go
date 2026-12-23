#!/bin/sh
# read-only: does the applied node config carry an L2 target for the rehearsal site
ls -l /opt/cdn-go/edge/current 2>/dev/null | head -5
python3 -I - <<'PY'
import glob, json, os
seen = 0
for p in glob.glob("/opt/cdn-go/edge/current/**/*.json", recursive=True) + glob.glob("/opt/cdn-go/agent/state/**/*.json", recursive=True):
    try:
        d = json.load(open(p))
    except Exception:
        continue
    def walk(o, path=""):
        global seen
        if isinstance(o, dict):
            for k, v in o.items():
                if k.lower() in ("l2", "l2_config_id", "l2configid", "l2_enabled"):
                    text = json.dumps(v)
                    print(os.path.basename(p), path + "/" + k, text[:400]); seen += 1
                walk(v, path + "/" + k)
        elif isinstance(o, list):
            for i, v in enumerate(o[:5]):
                walk(v, path + "[%d]" % i)
    walk(d)
print("matches", seen)
PY
journalctl -u cdn-agent --since "-8 min" --no-pager | grep -iE "config|l2|fail|error" | tail -6 | sed -E 's/.*cdn-agent\[[0-9]+\]: //' | cut -c1-200
timeout 5 bash -c '</dev/tcp/47.237.123.50/80' && echo "probe tcp ecs5:80 ok" || echo "probe tcp ecs5:80 failed"
echo STATE_DONE
