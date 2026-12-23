#!/bin/sh
# read-only: can this node reach the test origin
curl -s -m 8 -o /dev/null -w "origin code=%{http_code} time=%{time_total}\n" http://47.236.66.47:8081/
echo REACH_DONE
