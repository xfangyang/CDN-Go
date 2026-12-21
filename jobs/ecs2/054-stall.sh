# 只读诊断：请求卡住的位置。
/opt/cdn-go/agent/bin/cdn-agent --version 2>&1 | head -1
echo "--- http 80"
curl -sS -m 6 -o /dev/null -w "code=%{http_code} t=%{time_total}\n" -H 'Host: awm.pulsescdn.com' http://127.0.0.1/ 2>&1 | tail -1
curl -sS -m 6 -o /dev/null -w "code=%{http_code} t=%{time_total}\n" -H 'Host: unknown.example' http://127.0.0.1/ 2>&1 | tail -1
echo "--- https full verbose tail"
curl -sSkv -m 6 --resolve awm.pulsescdn.com:443:127.0.0.1 https://awm.pulsescdn.com/ -o /dev/null 2>&1 | grep -v '^\*   \|bytes data' | tail -n 14 | cut -c1-150
echo "--- worker state"
for p in $(pgrep -f 'nginx: worker'); do echo "pid $p $(grep State /proc/$p/status | tr -s '\t ' ' ') wchan=$(cat /proc/$p/wchan) fds=$(ls /proc/$p/fd | wc -l)"; done
echo "--- sockets"; ss -tn 2>/dev/null | awk '{print $1}' | sort | uniq -c
ss -tn | grep -E ':443 ' | head -5
echo "--- edge unit log"; journalctl -u cdn-edge -b --no-pager | tail -n 8 | cut -c1-220
echo "--- edge/logs"; ls -l /opt/cdn-go/edge/logs 2>&1 | head -5; tail -n 5 /opt/cdn-go/edge/logs/error.log 2>/dev/null | cut -c1-220
echo "--- current -> "; readlink /opt/cdn-go/edge/current; readlink /opt/cdn-go/agent/current 2>/dev/null
echo "--- done"
