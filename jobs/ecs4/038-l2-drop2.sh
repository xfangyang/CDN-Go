# read-only: how probe requests appear in node 5 access log, and any non-200 ones for the test site
f=/var/log/cdn-go/access.json
echo "lines with round2: $(grep -c 'round2=' $f)"
grep -m1 'round2=' $f | python3 -c 'import json,sys; d=json.loads(sys.stdin.read()); print(sorted(d)[:60])' 2>&1 | cut -c1-600
grep 'auto-test' $f | python3 -c '
import json,sys,collections
c=collections.Counter(); ex=[]
for l in sys.stdin:
    try: d=json.loads(l)
    except Exception: continue
    st=str(d.get("status"))
    c[st]+=1
    if st!="200" and len(ex)<6: ex.append({k:d.get(k) for k in ("@timestamp","time","status","uri","request_uri","upstream_status","upstream_addr","request_time","cache_status") if k in d})
print(dict(c))
for e in ex: print(e)' 2>&1 | cut -c1-300
free -m | sed -n 2p; dmesg -T 2>/dev/null | grep -ciE "segfault|oom-kill" ; journalctl -k --since "2026-12-24 15:00" --no-pager | grep -iE "nginx|segfault|oom" | tail -3 | cut -c1-200
echo DONE
