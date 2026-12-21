for t in 47.237.111.116:8081 172.31.192.1:8081; do curl -sS -m 6 -o /dev/null -w "$t code=%{http_code} t=%{time_total}\n" http://$t/ 2>&1 | tail -1; done
echo done
