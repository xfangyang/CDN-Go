N=/opt/cdn-go/edge/runtime/nginx/sbin/nginx
echo "http3 module: $($N -V 2>&1 | grep -c -- --with-http_v3_module)"
echo "global ipv6 addresses: $(ip -6 addr show scope global | grep -c inet6)"
echo "udp listeners on 443: $(ss -lun | grep -c ':443 ')   tcp 443: $(ss -ltn | grep -c ':443 ')   tcp6: $(ss -ltn | grep -c '\[::\]')"
R=$(readlink -f /opt/cdn-go/edge/current)
echo "quic/listen lines in live config:"
grep -rhoE "^\s*(listen [^;]*|http3 [a-z]+|quic_retry [a-z]+|add_header Alt-Svc[^;]*);" $R 2>/dev/null | sed 's/^ *//' | sort | uniq -c | head -14
curl -V | head -1; curl -V | grep -o HTTP3 | head -1
