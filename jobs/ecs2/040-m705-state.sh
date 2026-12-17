echo "== units"; systemctl is-active cdn-agent cdn-edge
/opt/cdn-go/bin/cdn-agent --version 2>/dev/null || ls /opt/cdn-go
echo "== ipset/iptables"; which ipset iptables; ipset list -n 2>&1 | head
echo "== agent log"; journalctl -u cdn-agent --no-pager -n 25 | cut -c1-250
echo "== nginx -V"; /opt/cdn-go/openresty/nginx/sbin/nginx -V 2>&1 | head -3 | cut -c1-300
echo "== sites conf"; ls /opt/cdn-go/openresty/nginx/conf 2>/dev/null | head; ls /opt/cdn-go 2>/dev/null
