# CDN 验收第 2 轮：挑战通过流程、错误答案、图片页、白名单、黑名单（测试站点，节点本机回环地址作为不同来源）。
for i in $(seq 1 18); do
  c=$(curl -sk -m 8 --resolve awm.pulsescdn.com:443:127.0.0.1 --interface 127.0.0.3 -o /dev/null -w '%{http_code}' https://awm.pulsescdn.com/index.html)
  w=$(curl -sk -m 8 --resolve awm.pulsescdn.com:443:127.0.0.1 --interface 127.0.0.4 -o /dev/null -w '%{http_code}' https://awm.pulsescdn.com/index.html)
  [ "$w" = "403" ] && break; sleep 5
done
echo "bundle: $(readlink /opt/cdn-go/edge/current | sed 's#.*/bundles/##')  (blacklist probe=$w)"
python3 - <<'EOF'
import subprocess, re, time, html, urllib.parse, tempfile, os
H = 'awm.pulsescdn.com'
def get(path, ip, jar=None, data=None):
    hf = tempfile.mktemp(); bf = tempfile.mktemp()
    cmd = ['curl','-sk','-m','20','--resolve',f'{H}:443:127.0.0.1','--interface',ip,'-D',hf,'-o',bf,'-w','%{http_code}']
    if jar: cmd += ['-b', jar, '-c', jar]
    if data is not None: cmd += ['-X','POST','--data',data]
    cmd.append(f'https://{H}{path}')
    code = subprocess.run(cmd, capture_output=True, text=True).stdout.strip()
    h = open(hf, errors='replace').read(); b = open(bf, errors='replace').read()
    os.remove(hf); os.remove(bf)
    return code, h, b
def title(b):
    m = re.search(r'<title>([^<]*)', b); return m.group(1) if m else ''
def fields(b):
    tok = re.search(r'name="token" value="([^"]*)"', b); back = re.search(r'name="back" value="([^"]*)"', b)
    return (html.unescape(tok.group(1)) if tok else None, html.unescape(back.group(1)) if back else '/')
def answer(kind, b):
    if kind == 'js':
        a, bb, c = map(int, re.search(r'var a=(\d+),b=(\d+),c=(\d+)', b).groups()); return str(a*bb+c)
    m = re.search(r"getElementById\('a'\)\.value='([^']*)'", b); return m.group(1)
def post(ip, token, ans, back, jar):
    d = urllib.parse.urlencode({'token': token, 'answer': ans, 'back': back})
    return get('/__cdn_cc/verify', ip, jar, d)
def line(name, ok, extra=''):
    print(('PASS ' if ok else 'FAIL ') + name + (' | ' + extra if extra else ''))

print('=== C 简单挑战：通过后放行')
for n, (kind, path, ip, wait) in enumerate([('js','/t/js','127.0.0.11',1),('shield5','/t/shield5','127.0.0.12',6),('click_simple','/t/click-simple','127.0.0.13',2),('slide_simple','/t/slide-simple','127.0.0.14',2)]):
    jar = tempfile.mktemp()
    c, h, b = get(path, ip, jar)
    tok, back = fields(b)
    if not tok: line(kind+' page', False, f'code={c} title={title(b)}'); continue
    ans = answer(kind, b); time.sleep(wait)
    c2, h2, b2 = post(ip, tok, ans, back, jar)
    loc = re.search(r'(?im)^location:\s*(\S+)', h2); ck = 'set-cookie' in h2.lower()
    c3, h3, b3 = get(path, ip, jar)
    line(f'{kind}: 挑战页->提交->放行', c == '503' and ck and title(b3) != 'Verifying your visit' and c3 != '503', f'page={c} verify={c2} loc={loc.group(1) if loc else None} cookie={ck} after={c3} title={title(b3)!r}')
    c4, h4, b4 = get(path, '127.0.0.19')  # 另一个来源不受影响
    line(f'{kind}: 其他来源仍被挑战', c4 == '503')
print('=== D 负面')
c, h, b = get('/t/js', '127.0.0.15'); tok, back = fields(b)
c2, h2, b2 = post('127.0.0.15', tok, '1', back, None)
line('JS 错误答案被拒绝', 'set-cookie' not in h2.lower(), f'verify={c2} title={title(b2)!r}')
c, h, b = get('/t/shield5', '127.0.0.16'); tok, back = fields(b); ans = answer('shield5', b)
c2, h2, b2 = post('127.0.0.16', tok, ans, back, None)
line('5 秒盾提前提交被拒绝', 'set-cookie' not in h2.lower(), f'verify={c2} title={title(b2)!r}')
c, h, b = get('/t/js', '127.0.0.17'); tok, back = fields(b); ans = answer('js', b)
c2, h2, b2 = post('127.0.0.18', tok, ans, back, None)   # 令牌绑定来源地址
line('令牌换来源地址后无效', 'set-cookie' not in h2.lower(), f'verify={c2}')
print('=== E 图片挑战页（出图；错误答案被拒）')
for kind, path in [('CAPTCHA','/t/captcha'),('ROTATE','/t/rotate'),('SLIDE','/t/slide'),('CLICK','/t/click')]:
    c, h, b = get(path, '127.0.0.21')
    img = len(re.findall(r'src="data:image', b))
    line(f'{kind} 页面带图片', c == '503' and img >= 1, f'code={c} images={img} bytes={len(b)}')
c, h, b = get('/t/captcha', '127.0.0.22'); tok, back = fields(b)
c2, h2, b2 = post('127.0.0.22', tok, 'zzzz', back, None)
line('CAPTCHA 错误答案被拒绝', 'set-cookie' not in h2.lower(), f'verify={c2} title={title(b2)!r}')
print('=== F 名单')
c, h, b = get('/', '127.0.0.3'); line('白名单 IP 访问 / 直接到源站', c == '200' and 'Verifying' not in b, f'code={c} len={len(b)}')
c, h, b = get('/t/js', '127.0.0.3'); line('白名单 IP 访问挑战路径也跳过挑战', 'Verifying' not in title(b), f'code={c}')
c, h, b = get('/index.html', '127.0.0.4'); line('黑名单 IP 直接拒绝', c == '403', f'code={c} title={title(b)!r}')
c, h, b = get('/', '127.0.0.20'); line('默认规则（点击验证）对新来源', c == '503' and 'click' in b.lower(), f'code={c}')
c, h, b = get('/', '127.0.0.1'); line('先前被 BLOCK 拉黑的 127.0.0.1 仍被拒', c == '403', f'code={c}')
c, h, b = get('/t/block', '127.0.0.23'); c2, h2, b2 = get('/index.html', '127.0.0.23')
line('BLOCK 拉黑后该来源后续请求被拒', c == '403' and c2 == '403', f'block={c} next={c2}')
EOF
echo "=== done"
