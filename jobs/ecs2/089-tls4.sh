B0=$(readlink /opt/cdn-go/edge/current)
for i in $(seq 1 30); do B=$(readlink /opt/cdn-go/edge/current); [ "$B" != "$B0" ] && break; sleep 4; done; sleep 6
echo "bundle: $B0 -> $(readlink /opt/cdn-go/edge/current)"
grep -c ssl_client_hello_by_lua_block /opt/cdn-go/edge/current/conf/default-https.conf /opt/cdn-go/edge/current/conf/nginx.conf
journalctl -u cdn-agent --since '-2 min' --no-pager | grep -c CONFIG_SYNTAX
python3 - <<'EOF'
import subprocess, time
H='awm.pulsescdn.com'
def hs(ip,p='/rate/t'):
    r=subprocess.run(['curl','-sk','-m','3','--resolve',f'{H}:443:127.0.0.1','--interface',ip,'-o','/dev/null','-w','%{http_code}',f'https://{H}{p}'],capture_output=True,text=True)
    return r.stdout.strip()
def line(n, ok, e=''): print(('PASS ' if ok else 'FAIL ')+n+(' | '+e if e else ''))
time.sleep(1.1)
a=[hs('127.0.10.1') for _ in range(5)]; line('低于限制：5 次握手放行', all(x=='404' for x in a), str(a))
time.sleep(1.1)
t=time.time(); a=[hs('127.0.10.2') for _ in range(60)]; el=time.time()-t
ok=a.count('404'); bad=a.count('000')
print(f'60 handshakes in {el:.2f}s: passed(404)={ok} dropped(000)={bad} other={sorted(set(x for x in a if x not in ("404","000")))}')
line('超过限制：握手被丢弃', bad>0)
line('每秒通过数不超过限制', ok <= 10*(int(el)+2), f'ok={ok}')
line('其他来源不受影响', hs('127.0.10.3')=='404')
time.sleep(2.2)
line('下一秒同来源恢复', hs('127.0.10.2')=='404')
EOF
echo "real-site check (SNI hit, below limit):"; curl -sk -m 5 --resolve awm.pulsescdn.com:443:127.0.0.1 --interface 127.0.10.9 -o /dev/null -w '%{http_code}\n' https://awm.pulsescdn.com/rate/zz
grep -c "no ssl_client_hello" /var/log/cdn-go/error.log
