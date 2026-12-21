# 只读：边缘进程与已加载配置状态。
systemctl status cdn-edge --no-pager 2>&1 | head -12 | cut -c1-200
ls -d /opt/cdn* /etc/cdn* /var/lib/cdn* 2>/dev/null
for d in /opt/cdn-edge /opt/cdn /var/lib/cdn-agent; do [ -d $d ] && { echo "== $d"; ls $d | head -20; }; done
echo "--- edge error log"
for f in $(ls /opt/cdn*/logs/error.log /var/log/cdn*/error.log /var/log/nginx/error.log 2>/dev/null); do echo "$f"; tail -n 15 $f | cut -c1-240; done
echo "--- ssl test local"
curl -sS -m 8 -o /dev/null -w 'code=%{http_code}\n' -k --resolve awm.pulsescdn.com:443:127.0.0.1 https://awm.pulsescdn.com/ 2>&1 | tail -2
echo "--- agent log"; journalctl -u cdn-agent --since '-5 min' --no-pager | tail -n 6 | cut -c1-240
echo "--- done"
