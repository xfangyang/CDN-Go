R=/opt/cdn-go/edge/runtime
BIN=$(find $R -name openresty -type f -perm -u+x | head -1); echo "bin=$BIN"
B=/opt/cdn-go/agent/bundles/1/runtime
ls $B; ls $B/conf | head -20
$BIN -V 2>&1 | head -2
$BIN -t -p $B -c $B/conf/nginx.conf 2>&1 | head -20
