python3 - <<'EOF'
import subprocess, urllib.parse
H='awm.pulsescdn.com'
q=lambda s: urllib.parse.quote(s, safe='')
def req(path, ip):
    c=subprocess.run(['curl','-sk','-m','10','--resolve',f'{H}:443:127.0.0.1','--interface',ip,'-o','/dev/null','-w','%{http_code}',f'https://{H}{path}'],capture_output=True,text=True).stdout.strip()
    return c
def line(n, ok, e=''): print(('PASS ' if ok else 'FAIL ')+n+(' | '+e if e else ''))
c=req('/index.html?x='+q('O:37:"Monolog\\Handler\\SyslogUdpHandler":1:{s:6:"socket";N;}'),'127.0.2.10'); line('PHP 反序列化：gadget 类被拦截', c=='403', f'code={c}')
c=req('/index.html?x='+q('O:8:"stdClass":0:{}'),'127.0.2.11'); line('PHP 反序列化：普通 stdClass 放行（设计如此）', c=='200', f'code={c}')
c=req('/index.html?x='+q('O:14:"PendingBroadcast":1:{s:1:"a";i:1;}'),'127.0.2.12'); line('PHP 反序列化：PendingBroadcast 被拦截', c=='403', f'code={c}')
EOF
