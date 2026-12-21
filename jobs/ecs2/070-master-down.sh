# 主控停机期间节点是否持续服务（节点本机请求测试站点；等待主控端口不可达后开始）。
for i in $(seq 1 60); do
  curl -sk -m 3 -o /dev/null https://47.236.66.47/ 2>/dev/null && alive=1 || alive=0
  [ $alive = 0 ] && break; sleep 5
done
echo "master reachable before test: $alive (0 = down)  at $(date -u +%T)"
H=awm.pulsescdn.com; R="--resolve $H:443:127.0.0.1 --interface 127.0.0.3"
for round in 1 2 3; do
  for p in /index.html "/index.html?id=1%20union%20select%201,2--" /nope; do
    echo "round $round $p -> $(curl -sk -m 10 $R -o /dev/null -w 'code=%{http_code} t=%{time_total}' https://$H$p)"
  done
  sleep 20
done
echo "agent: $(systemctl is-active cdn-agent) edge: $(systemctl is-active cdn-edge)"
journalctl -u cdn-agent --since '-3 min' --no-pager | grep -v FIREWALL_CONTROL | tail -n 4 | cut -c1-200
echo done
