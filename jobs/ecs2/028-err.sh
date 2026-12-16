curl -s -m 8 -o /dev/null -H "Host: awm.pulsescdn.com" http://127.0.0.1/
tail -4 /var/log/cdn-go/error.log | cut -c1-420
ls -ld /opt/cdn-go/edge /opt/cdn-go/edge/proxy_temp; ls -ld /opt/cdn-go /opt
