#!/bin/sh
# read-only: why does the forwarded port 20001 close at once
date '+now %H:%M:%S'
ss -ltn | grep -E ':2000[0-9] ' | awk '{print "listening", $4}'
mask() { sed -E 's/[A-Za-z0-9_+=-]{32,}/<masked>/g' | cut -c1-300; }
for f in $(find /var/log/cdn* /var/lib/cdn* /opt/cdn* -type f \( -name '*error*log*' -o -name '*stream*log*' -o -name '*stream*.json*' \) 2>/dev/null | head -8); do
  echo "== $f"; tail -n 8 "$f" | mask
done
echo "== edge journal"; journalctl -u cdn-edge --since '10 min ago' --no-pager -o cat | tail -n 8 | mask
curl -s -m 5 -o /dev/null -w "direct origin code=%{http_code}\n" http://47.236.66.47:8081/
echo STREAM_LOG_DONE
