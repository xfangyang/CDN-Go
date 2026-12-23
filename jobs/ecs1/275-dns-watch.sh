#!/bin/sh
# read-only: watch the line record on the authoritative server for 8 minutes, print every change
cat > /tmp/reh-watch.py <<'PY'
# ask the zone's authoritative server directly for A records (no resolver cache)
import socket, struct, sys, random
def query(server, name):
    tid = random.randrange(65536)
    q = struct.pack('>HHHHHH', tid, 0x0000, 1, 0, 0, 0)
    q += b''.join(bytes([len(p)]) + p.encode() for p in name.split('.')) + b'\0' + struct.pack('>HH', 1, 1)
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM); s.settimeout(5); s.sendto(q, (server, 53))
    d = s.recvfrom(4096)[0]; s.close()
    flags, qd, an = struct.unpack('>HHH', d[2:8]); i = 12
    def skip(i):
        while True:
            n = d[i]
            if n == 0: return i + 1
            if n >= 192: return i + 2
            i += 1 + n
    for _ in range(qd): i = skip(i) + 4
    out = []
    for _ in range(an):
        i = skip(i); t, _c, ttl, l = struct.unpack('>HHIH', d[i:i+10]); i += 10
        if t == 1: out.append(socket.inet_ntoa(d[i:i+l]))
        i += l
    return bool(flags & 0x0400), sorted(out)
import time
ns = socket.gethostbyname('vip7.alidns.com')
name = 'yw8wzsjis31o.pulsehighspeedcdn.com'
def answers():
    seen = set()
    for _ in range(8):
        try: seen.update(query(ns, name)[1])
        except OSError: pass
    return sorted(seen)
last = None; end = time.time() + 480
while time.time() < end:
    a = answers()
    if a != last:
        print(time.strftime('%T'), a, flush=True); last = a
    time.sleep(5)
print(time.strftime('%T'), 'end', flush=True)
PY
python3 -I /tmp/reh-watch.py; rm -f /tmp/reh-watch.py
echo WATCH_DONE
