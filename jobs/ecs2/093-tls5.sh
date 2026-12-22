sed -i '/TLSDBG/d' /opt/cdn-go/edge/current/lua/cdn/tls_guard.lua
python3 - <<'EOF2'
p='/opt/cdn-go/edge/current/lua/cdn/init.lua'
s=open(p).read()
if "ngx.ssl" not in s:
    s=s.replace("    require('cdn.tls_guard')\n","    require('cdn.tls_guard')\n    if ngx.config.subsystem == 'http' then pcall(require, 'ngx.ssl') end\n",1)
    open(p,'w').write(s)
EOF2
grep -c "ngx.ssl" /opt/cdn-go/edge/current/lua/cdn/init.lua
kill -HUP $(pgrep -f 'nginx: master' | head -1); sleep 4
python3 - <<'EOF'
import subprocess, time
H='awm.pulsescdn.com'
def hs(ip,p='/rate/t'):
    r=subprocess.run(['curl','-sk','-m','3','--resolve',f'{H}:443:127.0.0.1','--interface',ip,'-o','/dev/null','-w','%{http_code}',f'https://{H}{p}'],capture_output=True,text=True)
    return r.stdout.strip()
def line(n, ok, e=''): print(('PASS ' if ok else 'FAIL ')+n+(' | '+e if e else ''))
time.sleep(1.1)
a=[hs('127.0.12.1') for _ in range(5)]; line('低于限制：5 次握手放行', all(x=='404' for x in a), str(a))
time.sleep(1.1)
t=time.time(); a=[hs('127.0.12.2') for _ in range(60)]; el=time.time()-t
bad=a.count('000'); good=len(a)-bad
print(f'60 handshakes in {el:.2f}s: completed={good} dropped(000)={bad}')
line('超过限制：握手被丢弃', bad>0)
line('每秒完成数不超过限制', good <= 10*(int(el)+2), f'completed={good}')
line('其他来源不受影响', hs('127.0.12.3')=='404')
time.sleep(2.5)
line('下一秒同来源恢复握手', hs('127.0.12.4')=='404' and hs('127.0.12.2') in ('404','503','403'))
EOF
