# CDN 验收第 3 轮：CC 请求频率（宽松组：10 秒内同一地址超过 60 个同一路径或 200 个总请求）；缓存与范围请求。
H=awm.pulsescdn.com
for i in $(seq 1 18); do
  g=$(curl -sk -m 8 --resolve $H:443:127.0.0.1 --interface 127.0.0.40 -o /tmp/rb.$$ -w '%{http_code}' https://$H/probe-$i)
  grep -q 'Verifying' /tmp/rb.$$ && [ $i -gt 1 ] && break
  [ $i -ge 3 ] && break; sleep 5
done
echo "bundle: $(readlink /opt/cdn-go/edge/current | sed 's#.*/bundles/##')"
python3 - <<'EOF'
import subprocess, re
H='awm.pulsescdn.com'
def one(path, ip, extra=()):
    r = subprocess.run(['curl','-sk','-m','10','--resolve',f'{H}:443:127.0.0.1','--interface',ip,'-D','-','-o','/tmp/rb',*extra,'-w','\n%{http_code}',f'https://{H}{path}'],capture_output=True,text=True).stdout
    code = r.strip().splitlines()[-1]
    body = open('/tmp/rb',errors='replace').read()
    return code, r, body
def line(n, ok, e=''): print(('PASS ' if ok else 'FAIL ')+n+(' | '+e if e else ''))
print('=== G 请求频率（默认组=宽松）')
codes=[]
for i in range(75):
    c,h,b = one('/index.html','127.0.0.41'); codes.append((c, 'Verifying' in b or '滑' in b or 'slide' in b.lower() and c=='503'))
first_block = next((i for i,(c,_) in enumerate(codes) if c!='200'), None)
line('同一路径 75 次/10 秒后触发挑战', first_block is not None and 55 <= first_block <= 70, f'first non-200 at request #{None if first_block is None else first_block+1}; tail={codes[-1][0]}')
c,h,b = one('/index.html','127.0.0.42'); line('另一来源不受影响（正常 200 或首次挑战页）', c in ('200','503'), f'code={c}')
c,h,b = one('/index.html','127.0.0.41'); line('被限频来源仍被挑战（滑动验证页）', c=='503' and 'Verifying' in b, f'code={c}')
print('=== H 缓存与范围请求')
c,h,b = one('/index.html','127.0.0.3'); xs=re.search(r'(?im)^x-cache-status:\s*(.*)',h)
line('白名单来源 index.html 命中缓存', c=='200' and xs and 'HIT' in xs.group(1), xs.group(1).strip() if xs else '')
c,h,b = one('/index.html','127.0.0.3',('-H','Range: bytes=0-4')); line('Range 请求 206', c=='206', f'code={c} body={b!r}')
etag = re.search(r'(?im)^etag:\s*(\S+)', h)
c0,h0,b0 = one('/index.html','127.0.0.3'); et = re.search(r'(?im)^etag:\s*(\S+)',h0)
if et:
    c,h,b = one('/index.html','127.0.0.3',('-H',f'If-None-Match: {et.group(1)}')); line('If-None-Match 返回 304', c=='304', f'code={c}')
else:
    lm = re.search(r'(?im)^last-modified:\s*(.*)',h0).group(1).strip()
    c,h,b = one('/index.html','127.0.0.3',('-H',f'If-Modified-Since: {lm}')); line('If-Modified-Since 返回 304', c=='304', f'code={c}')
c,h,b = one('/index.html','127.0.0.3',('-H','Accept-Encoding: gzip')); line('带 Accept-Encoding 正常返回', c=='200', f'code={c}')
c,h,b = one('/nope-'+'x'*8,'127.0.0.3'); line('源站 404 被透传', c=='404', f'code={c}')
EOF
echo "=== done"
