journalctl -u cdn-agent --no-pager --since "17:34" | cut -c1-250 | tail -15
find /opt/cdn-go -name nginx.conf 2>/dev/null | head
for f in $(find /opt/cdn-go -name nginx.conf 2>/dev/null | head -2); do echo "== $f"; grep -n 'firewall\|mh.sock\|tls_guard\|client_hello' $f | head; ls -la $f; done
ls -la /opt/cdn-go/edge /opt/cdn-go/agent | head -20
ps aux | grep -c '[n]ginx'
