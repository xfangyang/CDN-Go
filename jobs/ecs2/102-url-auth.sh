sleep 25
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

params, newest = None, 0
for root in ('/var/lib', '/opt', '/etc', '/usr/local', '/run'):
    for base, _, files in os.walk(root):
        for name in files:
            path = os.path.join(base, name)
            try:
                if os.path.getsize(path) > 20_000_000:
                    continue
                raw = open(path, 'rb').read()
                if b'URL_AUTH' not in raw:
                    continue
                got = find(json.loads(raw))
                stamp = os.path.getmtime(path)
                if got and stamp > newest:
                    params, newest = got, stamp
            except Exception:
                pass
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
fetch('other path (not protected)', '/')
fetch('no signature', uri)
fetch('wrong key', signed(now, 'not-the-key-000000'))
fetch('expired timestamp', signed(now - 1000))
fetch('valid signature', signed(int(time.time())))
PY
python3 -I /root/urlauth.py
log=$(ls -t /var/log/cdn*/*access*.log /opt/cdn*/logs/*access*.log /var/log/cdn-edge/*.log 2>/dev/null | head -1)
[ -n "$log" ] && echo "log lines with auth-test: $(grep -c auth-test "$log"), lines still carrying a signature: $(grep -cE 'sign=[0-9a-f]{16}' "$log")" || echo "no access log file found"
