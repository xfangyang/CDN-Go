R=/opt/cdn-go/edge/runtime
ls $R/bin $R/nginx 2>/dev/null | head -20
BIN=$(find $R /opt/cdn-go -type f \( -name openresty -o -name nginx \) | head -3); echo "bin=$BIN"
grep -rn "ExecStart\|edge" /etc/systemd/system/cdn-edge.service | head -5
