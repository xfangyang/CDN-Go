#!/bin/sh
# read-only: probe the forward locally and show the live stream config and new log lines
mask() { sed -E 's/[A-Za-z0-9_+=-]{32,}/<masked>/g' | cut -c1-400; }
ps -o args= -C nginx | grep master | mask
prefix=$(ps -o args= -C nginx | sed -n 's/.*-p \([^ ]*\).*/\1/p' | head -1)
conf=$(ps -o args= -C nginx | sed -n 's/.*-c \([^ ]*\).*/\1/p' | head -1)
echo "prefix=$prefix conf=$conf"
ls -l /opt/cdn-go/agent/ | head -12 | awk '{print $NF, $(NF-2)}'
dir=$(dirname "${conf:-$prefix/conf/nginx.conf}")
echo "== files with 20001"; grep -rl '20001' "$dir" /opt/cdn-go/agent/current 2>/dev/null | head -8
for f in $(grep -rl '20001' "$dir" 2>/dev/null | grep -v '\.json$' | head -3); do echo "== $f"; grep -n -B6 -A14 'listen.*20001' "$f" | grep -viE 'secret|token|password|key' | mask; done
echo "== error_log directives"; grep -rhn 'error_log' "$dir" 2>/dev/null | head -6
before=$(wc -l < /var/log/cdn-go/error.log); sb=$(wc -l < /var/log/cdn-go/stream.json)
curl -sv -m 8 http://127.0.0.1:20001/ 2>&1 | grep -E 'Connected|Empty|HTTP/|closed' | head -6
sleep 2
echo "== new error.log lines"; tail -n +$((before+1)) /var/log/cdn-go/error.log | tail -n 8 | mask
echo "== new stream.json lines"; tail -n +$((sb+1)) /var/log/cdn-go/stream.json | tail -n 4 | mask
for f in "$prefix"/logs/error.log "$prefix"logs/error.log; do [ -s "$f" ] && { echo "== $f"; tail -n 8 "$f" | mask; }; done
echo PROBE_DONE
