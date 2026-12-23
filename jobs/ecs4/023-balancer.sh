#!/bin/sh
# read-only: where the balancer module lives and what search path nginx gets
d=$(dirname "$(readlink -f /opt/cdn-go/edge/current)")
find /opt/cdn-go/edge/runtime /opt/cdn-openresty -name 'balancer*.lua' 2>/dev/null | head
ls -d /opt/cdn-openresty 2>/dev/null || echo "/opt/cdn-openresty absent"
grep -rhn "lua_package_c\?path" "$d/runtime/conf" | cut -c1-420
grep -rln "require('ngx\.\|require 'ngx\.\|require(\"ngx\." "$d/runtime/lua" | sed "s#$d/runtime/lua/##" | tr '\n' ' '; echo
echo DONE
