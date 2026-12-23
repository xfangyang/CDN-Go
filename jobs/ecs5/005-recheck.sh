#!/bin/sh
# read-only: did the errors stop after initialization
date '+now %H:%M:%S'
systemctl is-active cdn-agent cdn-edge cdn-filebeat | tr '\n' ' '; echo
journalctl -u cdn-agent --since '20 min ago' --no-pager -o cat | grep 'Agent operation failed' | tail -n 3 | cut -c1-120
journalctl -u cdn-agent --since '2 min ago' --no-pager -o cat | grep -c 'Agent operation failed' | sed 's/^/errors in last 2 min: /'
echo RECHECK_DONE
