BIN=$(find /opt/cdn-go/edge -maxdepth 4 \( -name nginx -o -name openresty \) -type f 2>/dev/null | head -1); echo "bin=$BIN"
$BIN -V 2>&1 | head -2 | cut -c1-240
R=/opt/cdn-go/agent/bundles/22/runtime
$BIN -t -p $R -c $R/conf/nginx.conf 2>&1 | head -8 | cut -c1-300
