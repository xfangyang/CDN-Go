cat > /root/urlauth-redact.py <<'PY'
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

def current():
    files = sorted(glob.glob('/opt/cdn-go/agent/bundles/*/runtime/policy/config.json'), key=os.path.getmtime)
    logger = files[-1].replace('policy/config.json', 'lua/cdn/logger.lua')
    return files, 'url_auth' in open(logger).read()
for _ in range(48):
    files, fixed = current()
    if fixed:
        break
    time.sleep(5)
newest = os.path.getmtime(files[-1])
params = find(json.load(open(files[-1])))
agent = os.popen('/proc/$(systemctl show -p MainPID --value cdn-agent)/exe --version 2>/dev/null').read().strip()
print('running agent', agent, '| newest bundle', files[-1].split('/')[-4], '| logger has the fix:', fixed, '| edge runs', os.path.realpath('/opt/cdn-go/edge/current').split('/')[-2])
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
def rows():
    return [l for l in open(log, errors='replace') if 'auth-test' in l]
def carries(l):
    return bool(re.search(r'sign=[0-9a-f-]{10}', l))
def ask(label, path, referer=None):
    headers = {'Host': 't2.pulsescdn.com'}
    if referer:
        headers['Referer'] = referer
    req = urllib.request.Request('http://127.0.0.1' + path, headers=headers)
    try:
        got = urllib.request.urlopen(req, timeout=10).status
    except urllib.error.HTTPError as e:
        got = e.code
    except Exception as e:
        got = type(e).__name__
    print(f'{label:36s} -> {got}')
before = len(rows())
now = int(time.time())
ask('valid signature', signed(now))
ask('wrong key', signed(now, secret='not-the-key'))
ask('home with signed referer', '/', referer='http://t2.pulsescdn.com' + signed(now))
ask('home page', '/')
time.sleep(6)
new = rows()[before:]
print(f'new auth-test log lines {len(new)}, carrying a signature {sum(map(carries, new))}')
PY
python3 -I /root/urlauth-redact.py
