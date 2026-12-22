P=$(pgrep -f 'nginx: master' | head -1); echo "master pid=$P"; kill -HUP $P; sleep 3
for ip in 127.0.11.2 127.0.11.2 127.0.11.2; do curl -sk -m 5 --resolve awm.pulsescdn.com:443:127.0.0.1 --interface $ip -o /dev/null -w '%{http_code} ' https://awm.pulsescdn.com/rate/dbg; done; echo
tail -n 300 /var/log/cdn-go/error.log | grep TLSDBG | tail -n 6 | cut -c1-260
