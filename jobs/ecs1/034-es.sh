docker logs --tail 25 cdn-s8-es 2>&1 | cut -c1-260
ss -ltn | grep 9200
curl -sS -m 10 --cacert /opt/cdn-go-s8/es-ca.pem https://172.31.192.1:9200/ 2>&1 | head -3
curl -sS -m 10 --cacert /opt/cdn-go-s8/es-ca.pem https://127.0.0.1:9200/ 2>&1 | head -3
