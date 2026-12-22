F=/opt/cdn-go/edge/current/lua/cdn/tls_guard.lua
python3 - <<'EOF'
p='/opt/cdn-go/edge/current/lua/cdn/tls_guard.lua'
s=open(p).read()
if 'TLSDBG' not in s:
    s=s.replace("    local fw = firewall.config(policy.value)\n    if not fw then return end","    local fw = firewall.config(policy.value)\n    ngx.log(ngx.ERR, 'TLSDBG fw=', tostring(fw), ' limit=', tostring(fw and fw.tls_handshake_limit), ' enabled=', tostring(fw and fw.enabled))\n    if not fw then return end",1)
    s=s.replace("    local ip, key = M.text(raw)","    local ip, key = M.text(raw)\n    ngx.log(ngx.ERR, 'TLSDBG rawtype=', type(raw), ' len=', raw and #raw or -1, ' ip=', tostring(ip))",1)
    open(p,'w').write(s)
EOF
grep -c TLSDBG $F
systemctl cat cdn-edge | grep -E 'ExecReload|ExecStart' | head -3
systemctl reload cdn-edge 2>&1 | head -2; sleep 2
curl -sk -m 5 --resolve awm.pulsescdn.com:443:127.0.0.1 --interface 127.0.11.1 -o /dev/null -w '%{http_code}\n' https://awm.pulsescdn.com/rate/dbg
tail -n 200 /var/log/cdn-go/error.log | grep TLSDBG | tail -n 6 | cut -c1-260
