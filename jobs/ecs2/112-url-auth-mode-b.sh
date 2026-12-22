cat > /root/urlauth.py <<'PY'
# signs test URLs with the key the node received; prints status codes only, never the key or a signature
import glob, hashlib, json, os, sys, time, urllib.request, urllib.error

def find(node):
    if isinstance(node, dict):
        if node.get('type') == 'URL_AUTH' and isinstance(node.get('params'), dict) and node['params'].get('secret'):
            return node['params']
        node = list(node.values())
    if isinstance(node, list):
        for item in node:
            got = find(item)
            if got:
                return got
    return None

for _ in range(40):
    files = sorted(glob.glob('/opt/cdn-go/agent/bundles/*/runtime/policy/config.json'), key=os.path.getmtime)
    newest = os.path.getmtime(files[-1])
    params = find(json.load(open(files[-1])))
    if params and params.get('mode') == 'B':
        break
    time.sleep(5)
time.sleep(8)
if not params:
    print('no URL_AUTH policy on this node')
    sys.exit(0)
print('mode', params.get('mode'), 'skew', params.get('max_skew_seconds'), 'config age s', int(time.time() - newest))

def fetch(label, path):
    req = urllib.request.Request('http://127.0.0.1' + path, headers={'Host': 't2.pulsescdn.com'})
    try:
        code = urllib.request.urlopen(req, timeout=10).status
    except urllib.error.HTTPError as e:
        code = e.code
    except Exception as e:
        code = type(e).__name__
    print(f'{label:34s} -> {code}')

md5 = lambda s: hashlib.md5(s.encode()).hexdigest()
key, uri = params['secret'], '/auth-test/file.txt'
sp, tp = params.get('sign_param') or 'sign', params.get('time_param') or 't'
def signed(t, secret=key, path=uri):
    if params.get('mode') == 'A':
        return f'{path}?{sp}={md5(secret + path + str(t))}&{tp}={t}'
    return f'{path}?{sp}={t}-abc123-0-{md5(f"{path}-{t}-abc123-0-{secret}")}'
now = int(time.time())
def look(label, path):
    req = urllib.request.Request('http://127.0.0.1' + path, headers={'Host': 't2.pulsescdn.com'})
    try:
        res = urllib.request.urlopen(req, timeout=10)
    except urllib.error.HTTPError as e:
        res = e
    body = res.read(400).decode('utf-8', 'replace')
    import re
    title = re.search(r'<title>(.*?)</title>|<h1>(.*?)</h1>', body, re.S)
    print(f'{label:30s} -> {res.status if hasattr(res, "status") else res.code} server={res.headers.get("Server")} cache={res.headers.get("X-Cache")} page={(title.group(1) or title.group(2)) if title else body[:60].strip()!r}')

def code(path):
    req = urllib.request.Request('http://127.0.0.1' + path, headers={'Host': 't2.pulsescdn.com'})
    try:
        return urllib.request.urlopen(req, timeout=10).status
    except urllib.error.HTTPError as e:
        return e.code

def step(label, path):
    print(f'{label:52s} -> {code(path)}')
now = int(time.time())
step('1 valid signature', signed(now))
step('2 wrong key (failure 1)', signed(now, 'not-the-key-000000'))
step('3 valid right after', signed(int(time.time())))
step('4 expired timestamp (failure 2)', signed(now - 1000))
other = signed(now, path='/auth-test/other.txt').split('?')[1]
step('5 signature of another path (failure 3)', uri + '?' + other)
step('6 valid after 3 failures (not banned yet)', signed(int(time.time())))
step('7 home page', '/')
PY
python3 -I /root/urlauth.py
sleep 8
paths=$(grep -ohE "/[A-Za-z0-9_./*-]+\.log\*?" /opt/cdn-go/filebeat/*.yml /opt/cdn-go/edge/conf/*.conf 2>/dev/null | sort -u)
for f in $(ls $paths /var/log/cdn-go/* /opt/cdn-go/edge/logs/* 2>/dev/null | sort -u | head -20); do
  [ -f "$f" ] || continue
  echo "$f: $(wc -l < "$f") lines, auth-test $(grep -ac auth-test "$f"), auth-test with a signature $(grep -a auth-test "$f" | grep -cE "sign=[0-9a-f-]{10}")"
done
