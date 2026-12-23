#!/bin/sh
# read-only: first lines of the balancer error, file permissions and worker user
grep -n "\[error\]" /var/log/cdn-go/error.log | grep -i "balancer\|proxy.lua\|module" | tail -1 | cut -c1-600
n=$(grep -n "\[error\]" /var/log/cdn-go/error.log | tail -1 | cut -d: -f1); sed -n "$n,$((n+8))p" /var/log/cdn-go/error.log | cut -c1-500
namei -l /opt/cdn-go/edge/runtime/lualib/ngx/balancer.lua
ps -o user=,cmd= -C nginx | head -3 | cut -c1-120
echo DONE
