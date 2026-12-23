#!/bin/sh
# read-only: reach the new node's ports from the old server
for u in http://47.237.130.143:20001/ http://47.237.130.143:80/ http://47.237.123.50:20001/; do
  curl -sS -m 10 -o /dev/null -w "$u code=%{http_code} from=%{local_ip}\n" "$u" 2>&1 | tr '\n' ' '; echo
done
echo EXT_DONE
