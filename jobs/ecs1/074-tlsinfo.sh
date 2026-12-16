cat /opt/cdn-go-s8/master-configs/portal.yaml | sed 's/password.*/<redacted>/'
ls -la /opt/cdn-go-s8/master-tls
which certbot lego 2>&1 | head -2
ss -ltnp | grep -E ":80 |:443 " | cut -c1-120
