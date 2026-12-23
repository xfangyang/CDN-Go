#!/bin/sh
# read-only: is the S9 test origin still running and reachable on its public address
systemctl is-active cdn-s9-origin
ss -ltn | grep -c ':8081 ' | sed 's/^/listening 8081: /'
curl -s -m 5 -o /dev/null -w "local code=%{http_code}\n" http://127.0.0.1:8081/
curl -s -m 5 -o /dev/null -w "public code=%{http_code}\n" http://47.236.66.47:8081/
head -c 80 /opt/s9-origin/index.html; echo
echo ORIGIN_CHECK_DONE
