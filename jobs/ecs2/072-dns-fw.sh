echo "--- DNS (resolvers: system, 223.5.5.5, 8.8.8.8)"
for r in "" "@223.5.5.5" "@8.8.8.8"; do echo "awm.pulsescdn.com via ${r:-system}: $(dig +short +time=3 +tries=1 $r awm.pulsescdn.com A 2>/dev/null | tr '\n' ' ')"; done
echo "--- firewall control"
ls -ld /run/cdn-go* /var/run/cdn-go* 2>/dev/null; find / -name mh.sock -maxdepth 5 2>/dev/null | head -3
S=$(find / -name mh.sock -maxdepth 5 2>/dev/null | head -1)
[ -n "$S" ] && ls -l "$S" && stat -c '%a %U:%G' "$(dirname $S)"
[ -n "$S" ] && curl -s --unix-socket "$S" -m 5 -X POST -H 'Content-Type: application/json' -d '{"operation":"drain_bans","limit":5}' -w '\nhttp=%{http_code}\n' http://unix/firewall | head -5
echo "--- agent firewall log last 10 min"
journalctl -u cdn-agent --since '-10 min' --no-pager | grep -c FIREWALL
journalctl -u cdn-agent --since '-10 min' --no-pager | grep FIREWALL | sed -E 's/.*(FIREWALL[A-Z_0-9]*).*/\1/' | sort | uniq -c
echo "--- nginx location /firewall in conf"
grep -rn "firewall" /opt/cdn-go/agent/bundles/$(readlink /opt/cdn-go/edge/current | sed 's#.*/bundles/##; s#/runtime##')/runtime/conf/nginx.conf | head -5 | cut -c1-200
ipset list -n 2>&1 | head -5; which ipset nft 2>&1 | head -2
