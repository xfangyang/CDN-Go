#!/bin/sh
# read-only: reach the forwarded port from outside after the security group change
for h in 47.237.130.143 47.237.123.50 qskwtvu0v3u1.pulsehighspeedcdn.com; do
  for i in 1 2 3; do
    curl -sS -m 10 -o /tmp/s.body -w "$h:20001 code=%{http_code} via=%{remote_ip} " "http://$h:20001/" 2>&1 | tr '\n' ' '; head -c 12 /tmp/s.body 2>/dev/null; echo
  done
done
rm -f /tmp/s.body
curl -sS -m 6 -o /dev/null -w "unused port 20009 code=%{http_code}\n" http://47.237.130.143:20009/ 2>&1 | tr '\n' ' '; echo
echo EXT_DONE
