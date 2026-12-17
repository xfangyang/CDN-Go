grep -n 'error_log\|access_log' /opt/cdn-go/agent/bundles/11/runtime/conf/nginx.conf | head
journalctl -u cdn-edge --no-pager --since "-20min" -o cat | cut -c1-300 | tail -15
ls /opt/cdn-go/agent/bundles/11/runtime/lua/cdn /opt/cdn-go/agent/bundles/11/runtime/lua/cdn/cc 2>&1 | head -40
find / -name 'error.log' -mmin -30 2>/dev/null | head
