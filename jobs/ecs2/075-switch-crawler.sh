# 验收：搜索引擎爬虫（放行，需反查验证）与自动切换（每秒 30 次 → 5 秒盾，5 分钟后恢复）。
B0=$(readlink /opt/cdn-go/edge/current)
for i in $(seq 1 30); do B=$(readlink /opt/cdn-go/edge/current); [ "$B" != "$B0" ] && break; sleep 5; done; sleep 8
echo "bundle: $B0 -> $(readlink /opt/cdn-go/edge/current)"
python3 - <<'EOF'
import subprocess, time, re, concurrent.futures as cf
H='awm.pulsescdn.com'
def req(path, ip, ua=None):
    c=['curl','-sk','-m','10','--resolve',f'{H}:443:127.0.0.1','--interface',ip,'-o','/tmp/sb','-w','%{http_code}']
    if ua: c+=['-A',ua]
    c.append(f'https://{H}{path}')
    code=subprocess.run(c,capture_output=True,text=True).stdout.strip()
    return code, open('/tmp/sb',errors='replace').read()
def line(n, ok, e=''): print(('PASS ' if ok else 'FAIL ')+n+(' | '+e if e else ''))
print('=== M 爬虫')
c,b=req('/rate/c1','127.0.6.1',ua='Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)')
c2,b2=req('/rate/c2','127.0.6.2')
line('假冒 Googlebot（反查不通过）与普通请求一样处理', c==c2, f'googlebot-ua code={c} normal code={c2}')
time.sleep(3)
c,b=req('/rate/c3','127.0.6.1',ua='Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)')
line('验证结果缓存后仍不放行（不是 200 放行页）', c in ('404','503','403'), f'code={c}')
print('=== N 自动切换')
c,b=req('/rate/pre','127.0.6.10'); line('切换前：新来源直接到源站', c=='404', f'code={c}')
t0=time.time()
def hit(i): return req(f'/rate/b{i%7}',f'127.0.7.{10+i%200}')[0]
with cf.ThreadPoolExecutor(32) as ex: codes=list(ex.map(hit, range(900)))
el=time.time()-t0
print(f'burst: 900 requests in {el:.1f}s = {900/el:.0f} req/s')
time.sleep(4)
c,b=req('/rate/post','127.0.6.11'); shield='5' in re.sub(r'<[^>]+>','',b) and ('seconds' in b or '秒' in b)
line('切换后：新来源被 5 秒盾挑战', c=='503' and shield, f'code={c} title={re.search(r"<title>([^<]*)",b).group(1) if re.search(r"<title>([^<]*)",b) else None}')
c,b=req('/index.html','127.0.0.3'); line('白名单来源不受影响', c=='200', f'code={c}')
EOF
