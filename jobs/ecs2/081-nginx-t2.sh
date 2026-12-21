systemctl cat cdn-edge 2>/dev/null | grep -E 'ExecStart|ExecReload' | head -3
BIN=$(systemctl cat cdn-edge 2>/dev/null | grep -m1 ExecStart= | sed 's/ExecStart=//' | awk '{print $1}'); echo "bin=$BIN"
$BIN -V 2>&1 | head -3 | cut -c1-200
R=/opt/cdn-go/agent/bundles/22/runtime
$BIN -t -p $R -c $R/conf/nginx.conf 2>&1 | head -8 | cut -c1-300
sed -n 40,56p $R/conf/nginx.conf
