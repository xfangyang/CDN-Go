# 验收：防 TLS 握手攻击（重测；用 /rate/ 路径避开 CC 挑战，来源 127.0.9.x）。
python3 - <<'EOF'
import subprocess, time
H='awm.pulsescdn.com'
def hs(ip,p='/rate/t'):
    r=subprocess.run(['curl','-sk','-m','3','--resolve',f'{H}:443:127.0.0.1','--interface',ip,'-o','/dev/null','-w','%{http_code}',f'https://{H}{p}'],capture_output=True,text=True)
    return r.stdout.strip()
def line(n, ok, e=''): print(('PASS ' if ok else 'FAIL ')+n+(' | '+e if e else ''))
a=[hs('127.0.9.1') for _ in range(5)]; line('低于限制：5 次握手全部放行（源站 404）', all(x=='404' for x in a), str(a))
time.sleep(1.2)
t=time.time(); a=[hs('127.0.9.2') for _ in range(80)]; el=time.time()-t
ok=a.count('404'); bad=a.count('000')
print(f'80 handshakes in {el:.2f}s: passed={ok} dropped={bad} other={[x for x in a if x not in ("404","000")][:5]}')
line('超过限制：握手被丢弃', bad>0)
line('通过数不超过 每秒10×(耗时秒数向上取整+1)', ok <= 10*(int(el)+2), f'ok={ok}')
line('其他来源不受影响', hs('127.0.9.3')=='404')
time.sleep(2.5)
line('下一秒同来源恢复', hs('127.0.9.2')=='404')
EOF
