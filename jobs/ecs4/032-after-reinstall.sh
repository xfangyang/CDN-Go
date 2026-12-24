#!/bin/sh
# read-only: the reinstalled node, its runtime package and slice module
/opt/cdn-go/agent/bin/cdn-agent --version | head -1
for u in cdn-agent cdn-edge cdn-filebeat; do printf '%s=%s/%s ' "$u" "$(systemctl is-active $u)" "$(systemctl is-enabled $u)"; done; echo
python3 -I -c 'import json;print(sorted((r["component"],r["version"]) for r in json.load(open("/opt/cdn-go/agent/install/components.json"))))'
n=$(tr '\0' '\n' < /proc/$(pgrep -o -f "nginx: master")/cmdline | head -1); n=$(readlink /proc/$(pgrep -o -f "nginx: master")/exe)
echo "nginx: $n"
"$n" -V 2>&1 | head -1
echo "slice module: $("$n" -V 2>&1 | grep -c http_slice_module)"
curl -sk -o /dev/null -w "local https code=%{http_code}\n" --resolve demo.pulsescdn.com:443:127.0.0.1 https://demo.pulsescdn.com/
python3 -I - <<'PY'
import json, random, socket, struct, urllib.request
NAME = 'yw8wzsjis31o.pulsehighspeedcdn.com'
def doh(name, kind):
    return json.load(urllib.request.urlopen('https://dns.google/resolve?name=%s&type=%s' % (name, kind), timeout=10))
def ask(server, name):
    tid = random.randrange(65536)
    q = struct.pack('>HHHHHH', tid, 0, 1, 0, 0, 0) + b''.join(bytes([len(p)]) + p.encode() for p in name.split('.')) + b'\0\0\1\0\1'
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM); s.settimeout(5); s.sendto(q, (server, 53))
    r = s.recv(1500); n = struct.unpack('>H', r[6:8])[0]; i = len(q); out = []
    for _ in range(n):
        i += 2
        t, c, ttl, ln = struct.unpack('>HHIH', r[i:i+10]); i += 10
        if t == 1: out.append((socket.inet_ntoa(r[i:i+4]), ttl))
        i += ln
    return out
ns = [a['data'].rstrip('.') for a in doh('pulsehighspeedcdn.com', 'NS').get('Answer', [])]
print('ns', ns)
for host in ns[:2]:
    ip = socket.gethostbyname(host)
    for _ in range(6):
        print(host, ask(ip, NAME))
PY
echo DONE
