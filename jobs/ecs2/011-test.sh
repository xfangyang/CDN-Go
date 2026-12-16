BIN=/opt/cdn-go/edge/runtime/nginx/sbin/nginx
B=/opt/cdn-go/agent/bundles/1/runtime
$BIN -V 2>&1 | head -1
$BIN -t -p $B -c $B/conf/nginx.conf 2>&1 | head -20
