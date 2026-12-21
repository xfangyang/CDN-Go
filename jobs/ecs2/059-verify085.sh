echo "agent: $(/opt/cdn-go/agent/bin/cdn-agent --version | head -1)"
stat -c '%a %U:%G %n' /var/log/cdn-go /var/cache/cdn-go /var/cache/cdn-go-data /var/cache/cdn-go-data/cc /var/cache/cdn-go-data/acme 2>&1
ls /var/cache/cdn-go 2>&1 | head -8
echo "cc pool: $(ls /var/cache/cdn-go-data/cc 2>/dev/null | tr '\n' ' ')"; ls /var/cache/cdn-go-data/cc/SLIDE 2>/dev/null | wc -l
echo "--- edge"; systemctl is-active cdn-edge cdn-agent
readlink /opt/cdn-go/edge/current
echo "unlink errors since 5min:"; awk -v d="$(date -d '-5 min' '+%Y/%m/%d %H:%M:%S')" '$0 >= d' /var/log/cdn-go/error.log | grep -c 'unlink()'
echo "emerg since 5min:"; awk -v d="$(date -d '-5 min' '+%Y/%m/%d %H:%M:%S')" '$0 >= d' /var/log/cdn-go/error.log | grep -c 'emerg'
tail -n 3 /var/log/cdn-go/error.log | cut -c1-200
echo "--- dns"; getent hosts awm.pulsescdn.com | head -1
echo "--- site"
for i in 1 2; do curl -sS -m 10 -k -o /dev/null -w "https code=%{http_code} http=%{http_version} t=%{time_total}\n" --resolve awm.pulsescdn.com:443:127.0.0.1 https://awm.pulsescdn.com/ 2>&1 | tail -1; done
curl -sS -m 10 -k -D - -o /dev/null --resolve awm.pulsescdn.com:443:127.0.0.1 https://awm.pulsescdn.com/ 2>&1 | grep -i -E '^(HTTP|x-cache|server|via|age)' | head -5
echo done
