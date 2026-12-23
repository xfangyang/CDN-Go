#!/bin/sh
# read-only: is the new master host answering
ping -c 3 -W 2 172.31.192.5 2>&1 | tail -2
for p in 22 443 18443 9200; do if timeout 5 bash -c "</dev/tcp/172.31.192.5/$p" 2>/dev/null; then echo "port $p open"; else echo "port $p no answer"; fi; done
curl -sk -m 8 -o /dev/null -w "comm https code=%{http_code} time=%{time_total}\n" https://172.31.192.5:18443/monitor/install.sh
echo PROBE_DONE
