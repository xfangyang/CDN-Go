ls -la /opt/cdn-go/edge/ /opt/cdn-go/edge/logs 2>&1 | head -30
for f in /opt/cdn-go/edge/logs/error.log /opt/cdn-go/edge/runtime/logs/error.log /opt/cdn-go/edge/current/logs/error.log; do [ -f $f ] && { echo "== $f"; grep -E 'emerg|alert|crit|\[error\]' $f | tail -n 15 | cut -c1-400; }; done
