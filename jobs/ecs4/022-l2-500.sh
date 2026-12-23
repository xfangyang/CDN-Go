#!/bin/sh
# read-only: why the entry node answers 500 through the second layer
d=$(dirname "$(readlink -f /opt/cdn-go/edge/current)")
ls "$d" | tr '\n' ' '; echo; ls "$d/runtime" | tr '\n' ' '; echo; ls "$d/runtime/policy" 2>/dev/null | tr '\n' ' '; echo
for f in /var/log/cdn-go/error*.log /opt/cdn-go/edge/logs/error*.log /opt/cdn-go/edge/runtime/nginx/logs/error.log; do
  [ -f "$f" ] && { echo "== $f"; tail -8 "$f" | cut -c1-420 | sed -E 's/[A-Za-z0-9_+=-]{40,}/<masked>/g'; }
done
journalctl -u cdn-edge --since "-10 min" --no-pager | grep -iE "error|crit|alert|emerg" | tail -6 | cut -c1-420
echo DONE
