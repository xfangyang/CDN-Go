# read-only: web service errors on node 5 during the two-tier probe (query strings and long strings masked)
since="2026-12-24 15:01:00"
journalctl -u cdn-edge --since "$since" --no-pager | grep -iE "signal|exited|core|emerg|alert|segfault" | tail -5 | cut -c1-200
dmesg -T 2>/dev/null | grep -iE "nginx.*(segfault|trap)" | tail -3 | cut -c1-200
f=$(ls /opt/cdn-go/logs/nginx/error.log /opt/cdn-go/*/logs/error.log /var/log/cdn-go/*error*.log /var/log/cdn-go/*/error*.log 2>/dev/null | head -3)
echo "error logs: $f"
for l in $f; do echo "== $l"; awk '$1" "$2 >= "2026/12/24 15:01:00"' $l | grep -E "\[(error|crit|alert|emerg|warn)\]" | sed -E 's/\?[^ "]*/?…/g; s/[A-Za-z0-9+\/=_-]{32,}/<masked>/g; s/^[0-9\/]+ ([0-9:]+) \[([a-z]+)\] [0-9#]+: (\*[0-9]+ )?/\1 [\2] /' | cut -c1-240 | tail -8; done
echo DONE
