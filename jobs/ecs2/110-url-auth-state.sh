# ban state after the URL auth test, and whether signatures reached any log (counts only)
date '+now %H:%M:%S'
curl -s -m 8 -o /dev/null -w "home from loopback -> %{http_code}\n" -H "Host: t2.pulsescdn.com" http://127.0.0.1/
echo "services: $(systemctl is-active cdn-agent cdn-edge | tr '\n' ' ')"
for s in $(ipset list -n 2>/dev/null); do echo "set $s: $(ipset list "$s" -t | grep -i 'entries' | awk '{print $NF}') entries"; ipset list "$s" | grep -E '^127\.'; done
(iptables -S; iptables -t raw -S) 2>/dev/null | grep -i match-set
nft list ruleset 2>/dev/null | grep -nE '@.*drop|dport' | head -6
for f in $(grep -rlI --devices=skip auth-test /var/log/cdn-go /opt/cdn-go/edge/logs /opt/cdn-go/agent --exclude='*.lua' --exclude='*.json' 2>/dev/null | head -6); do
  echo "$f: auth-test lines $(grep -c auth-test "$f"), with a signature $(grep auth-test "$f" | grep -cE '[?&]sign=[0-9a-f-]{10}')"
done
