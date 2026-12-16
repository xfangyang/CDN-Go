# TEMP workaround until the fixed node version is released: let the worker traverse the Edge root.
chmod 0711 /opt/cdn-go/edge
sleep 1
for i in 1 2 3; do echo "-- request $i"; curl -s -m 8 -D - -o /dev/null -H "Host: awm.pulsescdn.com" http://127.0.0.1/ | grep -i "HTTP/\|x-cache\|^age\|cache-control"; sleep 1; done
