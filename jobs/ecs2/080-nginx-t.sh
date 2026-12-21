BIN=$(ls /opt/cdn-go/edge/*/bin/openresty /opt/cdn-go/edge/openresty/bin/openresty /usr/local/openresty/bin/openresty 2>/dev/null | head -1); [ -z "$BIN" ] && BIN=$(find /opt/cdn-go -name openresty -type f 2>/dev/null | head -1); echo "bin=$BIN"
cat /opt/cdn-go/agent/bundles/22/plan.json | head -c 400; echo
R=/opt/cdn-go/agent/bundles/22/runtime; ls $R $R/conf 2>&1 | head -20
$BIN -t -p $R -c $R/conf/nginx.conf 2>&1 | head -8 | cut -c1-300
grep -rn "tls_handshake\|ssl_client_hello" $R/conf 2>/dev/null | head -5 | cut -c1-200
