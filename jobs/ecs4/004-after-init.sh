#!/bin/sh
# read-only: node services, listeners and recent errors after initialization
systemctl is-active cdn-agent cdn-edge cdn-filebeat | tr '\n' ' '; echo
ss -ltn | awk 'NR>1 {print $4}' | grep -vE '127\.0\.0\.' | tr '\n' ' '; echo
curl -s -o /dev/null -m 5 -w "http local: %{http_code}\n" http://127.0.0.1/
for u in cdn-agent cdn-edge cdn-filebeat; do journalctl -u $u --since '10 min ago' --no-pager -o cat | grep -ciE 'error|fail' | sed "s/^/$u error lines: /"; done
journalctl -u cdn-agent --since '10 min ago' --no-pager -o cat | grep -iE 'error|fail' | tail -n 4 | sed -E 's/[A-Za-z0-9_+=-]{32,}/<masked>/g' | cut -c1-240
echo NODE_DONE
