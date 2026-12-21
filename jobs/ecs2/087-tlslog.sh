L=$(ls /var/log/cdn-go/*error* 2>/dev/null | head -3); echo "$L"
for f in $L; do tail -n 400 $f | grep -i -E 'tls_guard|client_hello|ssl_|lua' | tail -n 8 | cut -c1-300; done
sed -n 36,80p /opt/cdn-go/edge/current/lua/cdn/tls_guard.lua
