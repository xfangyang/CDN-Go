H=awm.pulsescdn.com
for ip in 127.0.14.1 127.0.14.2 127.0.0.3; do
  printf '%s -> ' $ip; curl -sk -m 5 --resolve $H:443:127.0.0.1 --interface $ip -o /tmp/b.out -w '%{http_code} ' https://$H/rate/x; head -c 80 /tmp/b.out | tr '\n' ' '; echo
done
echo "--- errors in last 2 minutes:"
awk -v d="$(date -d '-2 min' '+%Y/%m/%d %H:%M:%S')" '$0 >= d' /var/log/cdn-go/error.log | grep -ciE "\[error\]|\[crit\]|\[emerg\]"
