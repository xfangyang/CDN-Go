#!/bin/sh
# read-only: count the test site's requests in this node's raw access log
date '+now %FT%T'
ls /var/log/cdn-go/ | tr '\n' ' '; echo
for f in /var/log/cdn-go/*.json; do
  n=$(grep -c '"host":"demo.pulsescdn.com"' "$f"); echo "$f demo_requests=$n"
done
cat /var/log/cdn-go/access*.json 2>/dev/null | grep '"host":"demo.pulsescdn.com"' | grep -o '"status":"\{0,1\}[0-9]*' | tr -dc '0-9\n' | sort | uniq -c | tr '\n' ' '; echo
echo COUNT_DONE
