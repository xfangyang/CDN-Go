# CDN 验收第 4 轮：WAF（站点已开启 10 个内置模块为「防护」；自动封禁 60 秒内 3 次拦截，封禁 120 秒）。
H=awm.pulsescdn.com
for i in $(seq 1 24); do
  grep -q 'waf' /opt/cdn-go/agent/bundles/$(readlink /opt/cdn-go/edge/current | sed 's#.*/bundles/##; s#/runtime##')/runtime/conf/sites/1.conf 2>/dev/null && break; sleep 5
done
sleep 5
echo "bundle: $(readlink /opt/cdn-go/edge/current | sed 's#.*/bundles/##')"
python3 - <<'EOF'
import subprocess, urllib.parse
H='awm.pulsescdn.com'
def req(path, ip, method='GET', data=None, hdr=()):
    c=['curl','-sk','-m','10','--resolve',f'{H}:443:127.0.0.1','--interface',ip,'-o','/tmp/wb','-w','%{http_code}','-X',method]
    for h in hdr: c+=['-H',h]
    if data is not None: c+=['--data-binary',data]
    c.append(f'https://{H}{path}')
    code=subprocess.run(c,capture_output=True,text=True).stdout.strip()
    return code, open('/tmp/wb',errors='replace').read()
def line(n, ok, e=''): print(('PASS ' if ok else 'FAIL ')+n+(' | '+e if e else ''))
W='127.0.0.3'   # 白名单：跳过 CC，但不跳过 WAF
q=lambda s: urllib.parse.quote(s, safe='')
print('=== I 正常请求不被误杀')
for n,p in [('首页','/index.html'),('带参数',"/index.html?q=hello&page=2"),('含单引号的正常搜索词',"/index.html?q="+q("it's fine")),('正常中文参数','/index.html?q='+q('你好 世界'))]:
    c,b=req(p,W); line('正常 '+n, c in ('200','404'), f'code={c}')
print('=== J 攻击被拦截（白名单来源，只剩 WAF）')
cases=[('SQL 注入 union select',"/index.html?id="+q("1 union select user,password from users--")),
 ('SQL 注入 or 1=1',"/index.html?id="+q("1' or '1'='1")),
 ('XSS script 标签',"/index.html?q="+q("<script>alert(1)</script>")),
 ('XSS onerror',"/index.html?q="+q('<img src=x onerror=alert(1)>')),
 ('文件包含 ../etc/passwd',"/index.html?f="+q("../../../../etc/passwd")),
 ('文件包含 php://input',"/index.html?f="+q("php://input")),
 ('命令注入 ;cat /etc/passwd',"/index.html?cmd="+q(";cat /etc/passwd")),
 ('命令注入 $(id)',"/index.html?cmd="+q("$(id)")),
 ('Java 代码注入 Runtime.exec',"/index.html?x="+q("java.lang.Runtime.getRuntime().exec('id')")),
 ('OGNL/表达式 #_memberAccess',"/index.html?x="+q("(#_memberAccess=@ognl.OgnlContext@DEFAULT_MEMBER_ACCESS)")),
 ('PHP 代码注入 eval(',"/index.html?x="+q("<?php eval($_POST['a']);?>")),
 ('PHP 反序列化 O:8:',"/index.html?x="+q('O:8:"stdClass":0:{}')),
 ('模板注入 {{7*7}}',"/index.html?x="+q("{{7*7}}")),
 ('模板注入 ${7*7}',"/index.html?x="+q("${7*7}"))]
for i,(n,p) in enumerate(cases):
    ip=f'127.0.1.{10+i}'
    c,b=req(p,ip); line('拦截 '+n, c in ('403','406','444'), f'code={c}')
print('=== K POST 与头部')
c,b=req('/index.html','127.0.1.40','POST',"a=1' union select 1,2,3--",('Content-Type: application/x-www-form-urlencoded')); line('POST 体内 SQL 注入被拦截', c=='403', f'code={c}')
c,b=req('/index.html','127.0.1.41','GET',None,('User-Agent: () { :;}; /bin/bash -c "cat /etc/passwd"',)); line('Shellshock UA 被拦截', c=='403', f'code={c}')
c,b=req('/index.html','127.0.1.42','GET',None,('Cookie: sid=1 union select 1,2--',)); line('Cookie 内 SQL 注入被拦截', c=='403', f'code={c}')
c,b=req('/index.html','127.0.1.43','POST','--x\r\nContent-Disposition: form-data; name="f"; filename="a.php"\r\n\r\n<?php system($_GET[1]);?>\r\n--x--',('Content-Type: multipart/form-data; boundary=x',)); line('上传 .php 文件被拦截', c=='403', f'code={c}')
print('=== L 自动封禁（3 次拦截 / 60 秒）')
ip='127.0.1.60'; seen=[]
for i in range(4):
    c,b=req("/index.html?id="+q("1 union select 1,2--"),ip); seen.append(c)
c1,b1=req('/index.html',ip); line('封禁后同来源正常请求也被拒绝', c1=='403', f'attacks={seen} normal={c1}')
c2,b2=req('/index.html','127.0.1.61'); line('其他来源不受影响', c2 in ('200','404'), f'code={c2}')
EOF
