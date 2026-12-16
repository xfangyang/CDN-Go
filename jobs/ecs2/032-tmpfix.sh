# TEMP workaround until the fixed node version is released (code fixes are in main).
chmod 0711 /opt/cdn-go/edge/runtime
chmod -R a+rX /opt/cdn-go/edge/runtime/lualib
chmod 0711 /opt/cdn-go/edge/runtime/lualib
mkdir -p /opt/cdn-go/edge/acme && chmod 0755 /opt/cdn-go/edge/acme
printf 'abcdefghijklmnop_0123-XYZ.thumbprintthumbprintthumbprint1234' > /opt/cdn-go/edge/acme/abcdefghijklmnop_0123-XYZ; chmod 0644 /opt/cdn-go/edge/acme/abcdefghijklmnop_0123-XYZ
curl -s -m 8 -i -H "Host: awm.pulsescdn.com" http://127.0.0.1/.well-known/acme-challenge/abcdefghijklmnop_0123-XYZ | head -12
rm -f /opt/cdn-go/edge/acme/abcdefghijklmnop_0123-XYZ
