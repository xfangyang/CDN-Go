python3 - <<'EOF'
import subprocess, urllib.parse
H='awm.pulsescdn.com'
q=lambda s: urllib.parse.quote(s, safe='')
def req(path, ip, hdr=()):
    c=['curl','-sk','-m','10','--resolve',f'{H}:443:127.0.0.1','--interface',ip,'-o','/dev/null','-w','%{http_code}']
    for h in hdr: c+=['-H',h]
    return subprocess.run(c+[f'https://{H}{path}'],capture_output=True,text=True).stdout.strip()
def line(n, ok, e=''): print(('PASS ' if ok else 'FAIL ')+n+(' | '+e if e else ''))
def ser(cls): return 'O:%d:"%s":1:{s:1:"a";i:1;}' % (len(cls), cls)
c=req('/index.html?x='+q(ser('Monolog\\Handler\\SyslogUdpHandler')),'127.0.2.20'); line('PHP 反序列化：Monolog gadget 被拦截', c=='403', f'code={c}')
c=req('/index.html?x='+q(ser('PendingBroadcast')),'127.0.2.21'); line('PHP 反序列化：PendingBroadcast 被拦截', c=='403', f'code={c}')
c=req('/index.html?x='+q(ser('stdClass')),'127.0.2.22'); line('PHP 反序列化：普通对象放行', c=='200', f'code={c}')
EOF
