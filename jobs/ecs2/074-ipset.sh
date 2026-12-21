# CDN 验收：IPSET 封禁（全局 block_mode=IPSET，封禁 360 秒）。只封 127.0.5.x 测试来源地址。
B0=$(readlink /opt/cdn-go/edge/current)
for i in $(seq 1 30); do B=$(readlink /opt/cdn-go/edge/current); [ "$B" != "$B0" ] && break; sleep 5; done
sleep 8; echo "bundle: $B0 -> $(readlink /opt/cdn-go/edge/current)"
S=/opt/cdn-go/edge/run/mh.sock
echo "drain_bans idle: $(curl -s --unix-socket $S -m 5 -X POST -H 'Content-Type: application/json' -d '{"operation":"drain_bans","limit":5}' http://unix/firewall)"
echo "ipset sets before:"; ipset list -n 2>&1 | head -5
H=awm.pulsescdn.com; R="--resolve $H:443:127.0.0.1"
echo "ban trigger: $(curl -sk -m 8 $R --interface 127.0.5.1 -o /dev/null -w '%{http_code}' https://$H/t/block)"
echo "same source again: $(curl -sk -m 8 $R --interface 127.0.5.1 -o /dev/null -w '%{http_code}' https://$H/index.html)"
sleep 12
echo "ipset sets after:"; ipset list -n 2>&1 | head -5
for s in $(ipset list -n 2>/dev/null); do echo "== $s"; ipset list $s 2>/dev/null | grep -E '127\.0\.5|Number of entries|Type|timeout' | head -6; done
echo "kernel-banned source now: $(curl -sk -m 5 $R --interface 127.0.5.1 -o /dev/null -w 'code=%{http_code} t=%{time_total}' https://$H/index.html 2>&1 | tail -1) (expect timeout/000)"
echo "other source: $(curl -sk -m 8 $R --interface 127.0.5.2 -o /dev/null -w '%{http_code}' https://$H/nope)"
echo "agent errors: $(journalctl -u cdn-agent --since '-2 min' --no-pager | grep -c -E 'FIREWALL|ipset')"
journalctl -u cdn-agent --since '-2 min' --no-pager | grep -i -E 'ipset|ban' | tail -n 3 | cut -c1-200
echo done
