#!/bin/sh
# read-only: what are the unattributed requests
python3 -I - <<'PY'
# read-only: group the site's raw log lines that carry no site id, or are ACME checks
import json, collections
c = collections.Counter()
for line in open('/var/log/cdn-go/access.json', errors='replace'):
    try: d = json.loads(line)
    except Exception: c['unparsable'] += 1; continue
    if d.get('host') != 'demo.pulsescdn.com': continue
    uri = str(d.get('uri') or d.get('request_uri') or '')
    acme = uri.startswith('/.well-known/acme-challenge/')
    sid = str(d.get('site_id') or '')
    if acme or sid in ('', '0', '-') or str(d.get('status')) == '400':
        c[('status', str(d.get('status')), 'site_id', sid or 'empty', 'acme' if acme else uri[:12], str(d.get('scheme', '')), str(d.get('server_port', '')))] += 1
for k, v in c.most_common(12): print(v, k)
print('keys:', ','.join(sorted(d.keys()))[:600])
PY
echo DIFF_DONE
