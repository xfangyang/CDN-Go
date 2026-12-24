# read-only: did the web service workers change during the probe (i.e. a reload)
grep 'round2=' /var/log/cdn-go/access.json | python3 -c '
import json,sys,re
prev=None
for l in sys.stdin:
    d=json.loads(l); key=(d.get("config_version"), d.get("worker_pid"))
    i=int(re.search(r"round2=(\d+)", d.get("args","")).group(1))
    if i in (0,40,41,43,44,157,158,160,161,199) or (prev and prev[0]!=key[0]): print(i, d["@timestamp"][11:19], "config", key[0], "worker", key[1], "status", d["status"], "t", d.get("request_time"))
    prev=key'
journalctl -u cdn-edge -u cdn-agent --since "2026-12-24 15:04:00" --until "2026-12-24 15:09:00" --no-pager | grep -iE "reload|apply|config" | sed -E 's/[A-Za-z0-9+\/=_-]{32,}/<masked>/g' | cut -c1-200 | head -10
grep -E "^2026/12/24 15:0[4-8]" /opt/cdn-go/edge/logs/error.log | grep -ciE "reconfigur|signal" 
echo DONE
