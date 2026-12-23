#!/bin/sh
# read-only: what the master logged at the moment of one agent 500
journalctl -u cdn-s8-master-api --since "22:50:55" --until "22:51:05" --no-pager | grep -iE "agent|500|error|warn" | sed -E 's/.*cdn-master\[[0-9]+\]: //; s/args=.*(code=)/args=<omitted> \1/; s/[A-Za-z0-9_+=-]{32,}/<masked>/g' | cut -c1-360 | head -14
echo "lines=$(journalctl -u cdn-s8-master-api --since 22:50:55 --until 22:51:05 --no-pager | wc -l)"
ls -t /opt/cdn-go-s8/logs /var/log/cdn-go* 2>/dev/null | head -5
echo DONE
