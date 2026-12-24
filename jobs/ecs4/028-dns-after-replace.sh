#!/bin/sh
# read-only: what the authoritative nameservers answer for the line record, and this node's state
for u in cdn-agent cdn-edge cdn-filebeat; do printf '%s=%s ' "$u" "$(systemctl is-active $u)"; done; echo
curl -sk -m 10 -o /dev/null -w "local https code=%{http_code}\n" --resolve demo.pulsescdn.com:443:127.0.0.1 https://demo.pulsescdn.com/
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
