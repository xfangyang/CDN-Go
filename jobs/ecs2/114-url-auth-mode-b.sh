cat > /root/urlauth.py <<'PY'
# signs test URLs with the key the node received; prints status codes only, never the key or a signature
import glob, hashlib, json, os, re, sys, time, urllib.request, urllib.error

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

for _ in range(36):
    files = sorted(glob.glob('/opt/cdn-go/agent/bundles/*/runtime/policy/config.json'), key=os.path.getmtime)
    newest = os.path.getmtime(files[-1])
    params = find(json.load(open(files[-1])))
    if params and params.get('mode') == 'B':
        break
    time.sleep(5)
bundle = files[-1].split('/')[-4]
logger = files[-1].replace('policy/config.json', 'lua/cdn/logger.lua')
print('newest bundle', bundle, '| logger has the fix:', 'url_auth' in open(logger).read(), '| edge runs', os.path.realpath('/opt/cdn-go/edge/current').split('/')[-2])
time.sleep(10)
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
log = '/var/log/cdn-go/access.json'
def signed_lines():
    rows = [l for l in open(log, errors='replace') if 'auth-test' in l]
    return len(rows), sum(1 for l in rows if re.search(r'sign=[0-9a-f-]{10}', l))
before = signed_lines()
now = int(time.time())
step('1 valid signature', signed(now))
step('2 unsigned (failure 1)', uri)
step('3 wrong key (failure 2)', signed(now, 'not-the-key-000000'))
step('4 valid right after', signed(int(time.time())))
step('5 expired timestamp (failure 3)', signed(now - 1000))
step('6 valid after 3 failures (not banned)', signed(int(time.time())))
step('7 home page', '/')
step('8 unsigned (failure 4, bans)', uri)
step('9 valid signature while banned', signed(int(time.time())))
time.sleep(5)
after = signed_lines()
print(f'new auth-test log lines {after[0] - before[0]}, new lines carrying a signature {after[1] - before[1]}')
PY
python3 -I /root/urlauth.py
