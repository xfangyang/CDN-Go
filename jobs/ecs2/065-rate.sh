H=awm.pulsescdn.com
python3 - <<'EOF'
import subprocess, time
H='awm.pulsescdn.com'
def one(path, ip):
    r = subprocess.run(['curl','-sk','-m','10','--resolve',f'{H}:443:127.0.0.1','--interface',ip,'-o','/tmp/rb','-w','%{http_code}',f'https://{H}{path}'],capture_output=True,text=True).stdout.strip()
    return r, open('/tmp/rb',errors='replace').read()
def line(n, ok, e=''): print(('PASS ' if ok else 'FAIL ')+n+(' | '+e if e else ''))
c,b = one('/rate/warm','127.0.0.50'); print('warm', c)
t0=time.time(); res=[]
for i in range(80):
    c,b = one('/rate/a','127.0.0.51'); res.append((c,'Verifying' in b))
el=time.time()-t0
idx = next((i for i,(c,v) in enumerate(res) if v), None)
line('同一路径超过 60 次/10 秒触发滑动验证', idx is not None, f'first challenge at #{None if idx is None else idx+1} of 80, elapsed {el:.1f}s, codes={sorted(set(c for c,_ in res))}')
c,b = one('/rate/a','127.0.0.51'); line('该来源之后继续被挑战', c=='503' and 'Verifying' in b, f'code={c}')
c,b = one('/rate/a','127.0.0.52'); line('另一来源不受影响', c in ('200','404'), f'code={c}')
# 总请求阈值 200/10s：不同路径
t0=time.time(); res=[]
for i in range(230):
    c,b = one(f'/rate/u{i}','127.0.0.53'); res.append((c,'Verifying' in b))
idx = next((i for i,(c,v) in enumerate(res) if v), None)
line('不同路径超过 200 次/10 秒触发挑战', idx is not None, f'first challenge at #{None if idx is None else idx+1} of 230, elapsed {time.time()-t0:.1f}s')
EOF
