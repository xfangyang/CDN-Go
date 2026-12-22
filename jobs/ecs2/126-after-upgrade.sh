# read only: agent version, region database, generated configuration and errors after the 0.8.13 upgrade
/opt/cdn-go/agent/bin/cdn-agent --version 2>&1 | head -2
systemctl is-active cdn-agent cdn-edge
echo "== geo"; ls -la /opt/cdn-go/agent/geo 2>&1
echo "== config files that use the new features (newest first)"
grep -rlE "ip2region_v4|waf\.json|cdn\.tls_hello" /opt/cdn-go/edge /opt/cdn-go/agent --include=*.conf 2>/dev/null | xargs -r ls -lt 2>/dev/null | head -8 | awk '{print $6, $7, $8, $9}'
echo "== newest conf files"; find /opt/cdn-go/edge /opt/cdn-go/agent -name '*.conf' -mmin -15 2>/dev/null | head -10
echo "== log files"; ls -la /opt/cdn-go/edge/logs 2>&1 | head -12
echo "== recent errors"
journalctl -u cdn-agent --since '10 min ago' --no-pager 2>/dev/null | grep -iE 'error|fail|panic' | sed -E 's/[A-Za-z0-9_\/+-]{40,}/***/g' | cut -c1-200 | tail -8
tail -n 200 /opt/cdn-go/edge/logs/error.log 2>/dev/null | grep -E '\[(emerg|alert|crit|error)\]' | grep "$(date +%Y/%m/%d)" | sed -E 's/[A-Za-z0-9_\/+-]{40,}/***/g' | cut -c1-200 | tail -8
echo END
