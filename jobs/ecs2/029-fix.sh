# TEMP workaround until the fixed node version is released.
chmod 0711 /opt/cdn-go /opt/cdn-go/edge
sleep 1
for i in 1 2 3; do echo "-- request $i"; curl -s -m 8 -D - -o /dev/null -H "Host: awm.pulsescdn.com" http://127.0.0.1/ | grep -i "HTTP/\|x-cache\|^age\|cache-control"; sleep 1; done
tail -2 /var/log/cdn-go/error.log | cut -c1-300
