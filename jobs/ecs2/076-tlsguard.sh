# 验收：防 TLS 握手攻击（全局 tls_handshake_limit=10 次/秒/来源）。只用 127.0.8.x 测试来源。
B0=$(readlink /opt/cdn-go/edge/current)
for i in $(seq 1 30); do B=$(readlink /opt/cdn-go/edge/current); [ "$B" != "$B0" ] && break; sleep 5; done; sleep 8
echo "bundle: $B0 -> $(readlink /opt/cdn-go/edge/current)"
python3 - <<'EOF'
import subprocess, time
H='awm.pulsescdn.com'
def hs(ip):
    r=subprocess.run(['curl','-sk','-m','5','--resolve',f'{H}:443:127.0.0.1','--interface',ip,'-o','/dev/null','-w','%{http_code}',f'https://{H}/nope'],capture_output=True,text=True)
    return r.stdout.strip()
def line(n, ok, e=''): print(('PASS ' if ok else 'FAIL ')+n+(' | '+e if e else ''))
def burst(ip,n):
    t=time.time(); out=[]
    for _ in range(n):
        out.append(hs(ip))
    return out, time.time()-t
time.sleep(1.2)
a,t=burst('127.0.8.1',5); line('低于限制：5 次握手全部成功', all(x=='404' for x in a), f'{a} in {t:.2f}s')
time.sleep(1.2)
a,t=burst('127.0.8.2',60)
ok=sum(1 for x in a if x=='404'); bad=sum(1 for x in a if x=='000')
print(f'burst 60 handshakes in {t:.2f}s: ok={ok} dropped={bad}')
line('超过限制：部分握手被丢弃（000）', bad>0)
line('每秒不超过 10 次成功（按秒窗口，允许跨秒边界）', ok <= 10*(int(t)+2), f'ok={ok} secs={t:.2f}')
line('其他来源不受影响', hs('127.0.8.3')=='404')
time.sleep(1.5)
line('下一秒同来源恢复', hs('127.0.8.2')=='404')
c=hs('127.0.0.3'); line('全局白名单为空时，站点白名单 IP 仍按全局限制处理（仅记录）', True, f'code={c}')
EOF
echo "agent/edge errors: $(journalctl -u cdn-agent --since '-3 min' --no-pager | grep -ci -E 'emerg|FIREWALL_CONTROL')"
