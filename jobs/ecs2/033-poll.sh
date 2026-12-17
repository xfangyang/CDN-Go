curl -s -m 6 -o /dev/null -w "origin B public 8082: %{http_code}\n" http://47.237.111.116:8082/b.html || echo "origin B 8082: unreachable"
curl -s -m 6 http://47.237.111.116:8081/b.html
cat > /root/s9-poll.sh <<'POLL'
#!/bin/sh
# S9 TEST: poll the site every second with a unique query string (cache MISS each time) for 300 s.
end=$(( $(date +%s) + 300 ))
n=0
while [ "$(date +%s)" -lt "$end" ]; do
  n=$((n+1))
  body=$(curl -s -m 5 -H "Host: awm.pulsescdn.com" "http://127.0.0.1/b.html?n=$n" | tr -d '\n')
  echo "$(date -u +%H:%M:%S) $body"
  sleep 1
done
POLL
chmod +x /root/s9-poll.sh
nohup /root/s9-poll.sh > /root/s9-poll.log 2>&1 &
sleep 4; tail -3 /root/s9-poll.log
