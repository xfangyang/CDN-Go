ls -la /opt/cdn-go/edge | head -30
ls -ld /opt/cdn-go/edge/proxy_temp /opt/cdn-go/edge/proxy_temp/* 2>&1 | head
cat /etc/systemd/system/cdn-edge.service | grep -i "exec\|user" 
ps -eo user,pid,args | grep "[n]ginx" | head -5 | cut -c1-160
grep -m3 "^user\|proxy_temp\|cache" /opt/cdn-go/agent/bundles/6/conf/nginx.conf 2>/dev/null | head; ls /opt/cdn-go/agent/bundles
