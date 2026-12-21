for i in 1 2; do curl -sS -m 10 -k -o /dev/null -w "https code=%{http_code} http=%{http_version} t=%{time_total}\n" --resolve awm.pulsescdn.com:443:127.0.0.1 https://awm.pulsescdn.com/ 2>&1 | tail -1; done
curl -sS -m 10 -o /dev/null -w "http80 code=%{http_code}\n" -H 'Host: awm.pulsescdn.com' http://127.0.0.1/ 2>&1 | tail -1
echo "--- agent"; /opt/cdn-go/agent/bin/cdn-agent --version | head -1; journalctl -u cdn-agent --since '-3 min' --no-pager | tail -n 4 | cut -c1-200
echo "--- master reach"; curl -sk -m 8 -o /dev/null -w "master=%{http_code}\n" https://172.31.192.1:18443/ 2>&1 | tail -1
echo "--- done"
