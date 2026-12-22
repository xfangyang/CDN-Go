for i in $(seq 1 30); do v=$(/opt/cdn-go/agent/cdn-agent --version 2>/dev/null || true); systemctl is-active cdn-agent >/dev/null; [ -n "$(ls -t /opt/cdn-go/agent/bundles | head -1)" ] && break; sleep 2; done
sleep 100
echo "agent: $(systemctl is-active cdn-agent) edge: $(systemctl is-active cdn-edge)"
grep -c "ngx.ssl" /opt/cdn-go/edge/current/lua/cdn/init.lua
grep -c TLSDBG /opt/cdn-go/edge/current/lua/cdn/tls_guard.lua
ls -t /opt/cdn-go/agent/bundles | head -2
journalctl -u cdn-agent --since "-5min" --no-pager | grep -iE "version|upgrade|error" | tail -5 | cut -c1-200
python3 - <<'EOF'
import subprocess, time
H='awm.pulsescdn.com'
def hs(ip):
    return subprocess.run(['curl','-sk','-m','3','--resolve',f'{H}:443:127.0.0.1','--interface',ip,'-o','/dev/null','-w','%{http_code}',f'https://{H}/rate/t'],capture_output=True,text=True).stdout.strip()
print('normal:',hs('127.0.13.1'))
print('limit(0=default): handshake burst of 40 completed =', sum(1 for _ in range(40) if hs('127.0.13.2')!='000'),'/40 (default limit 0 = off, expect 40)')
EOF
