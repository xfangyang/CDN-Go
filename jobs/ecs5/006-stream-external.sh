#!/bin/sh
# read-only: reach node one's forwarded port over its public address from another host
curl -sS -m 10 -o /dev/null -w "ecs4 public:20001 code=%{http_code}\n" http://47.237.130.143:20001/ 2>&1 | tr '\n' ' '; echo
curl -sS -m 10 -o /dev/null -w "ecs4 closed port code=%{http_code}\n" http://47.237.130.143:20009/ 2>&1 | tr '\n' ' '; echo
echo EXT_DONE
