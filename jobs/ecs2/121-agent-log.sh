# agent errors since the upgrade, keeping upper-case error codes and masking everything token-like
cat > /root/mask.py <<'PY'
import re, sys
keep = re.compile(r'[A-Z][A-Z0-9_]*_[A-Z0-9_]+')
for line in sys.stdin:
    print(re.sub(r'[A-Za-z0-9+/_=-]{24,}', lambda m: m.group(0) if keep.fullmatch(m.group(0)) else '***', line.rstrip())[:200])
PY
echo "--- error kinds since 13:40"
journalctl -u cdn-agent --since "-5min" --no-pager -o cat 2>/dev/null | python3 -I /root/mask.py | sed -E 's/^[0-9\/]{10} [0-9:]{8} //' | sort | uniq -c | sort -rn | head -10
echo "--- starts"
journalctl -u cdn-agent --since "-5min" --no-pager -o short 2>/dev/null | grep -E "Started|Stopped|Main process exited|Failed with|Scheduled restart" | awk '{ $1=""; $2=""; print }' | python3 -I /root/mask.py | tail -12
echo "agent now $(/opt/cdn-go/agent/bin/cdn-agent --version), service since $(systemctl show -p ActiveEnterTimestamp --value cdn-agent)"
echo "--- upgrade files"
find /opt/cdn-go/agent/upgrades /opt/cdn-go/agent/state -maxdepth 3 -type f -mmin -90 -printf '%TH:%TM %s %p\n' 2>/dev/null | sort | tail -8
for f in $(find /opt/cdn-go/agent/upgrades -maxdepth 3 -type f -name '*.json' -mmin -90 2>/dev/null | head -3); do
  python3 -I -c '
import json,sys
d=json.load(open(sys.argv[1]))
print(sys.argv[1].split("/")[-1], {k:v for k,v in d.items() if isinstance(v,(str,int,bool)) and any(w in k.lower() for w in ("stage","state","status","version","error","phase","rolled","healthy")) and len(str(v))<40})' $f
done
rm -f /root/mask.py
