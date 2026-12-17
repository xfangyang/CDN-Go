journalctl -u cdn-agent --no-pager --since "-15min" -o cat | cut -c1-300 | tail -8
ls /opt/cdn-go/agent/bundles
B=/opt/cdn-go/agent/bundles/11/runtime
ls $B $B/conf 2>&1 | head -20
find /opt/cdn-go -name error.log | head -3
for f in $(find /opt/cdn-go -name error.log | head -2); do echo "== $f"; tail -n 12 $f | cut -c1-300; done
NG=$(find /opt/cdn-go -type f -name nginx -perm -u+x | head -1); echo "ng=$NG"
$NG -t -p $B -c $B/conf/nginx.conf 2>&1 | head -10 | cut -c1-300
