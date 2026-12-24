#!/bin/sh
# approved 2026-12-24: traffic through the second layer for the stats check (read-only GETs)
d=$(mktemp -d)
cat > "$d/p.py" <<'PY'
"""Wait until node 5 answers through the second layer, then send distinct URLs and report what the client saw."""
import collections, concurrent.futures, http.client, time


def get(path):
    h = http.client.HTTPConnection('47.237.130.143', 80, timeout=30)
    try:
        h.request('GET', path, headers={'Host': 'auto-test.pulsescdn.com'})
        r = h.getresponse()
        r.read()
        return str(r.status), r.getheader('Via') or '-'
    except Exception as e:  # the point is to record what the client saw
        return type(e).__name__, '-'
    finally:
        h.close()


warm = 0
for attempt in range(60):
    status, via = get(f'/?l2warm={attempt}')
    warm += 1
    if 'L2:' in via:
        break
    time.sleep(5)
print(f'warmup_sent={warm} last_status={status} via={via}')
if 'L2:' in via:
    with concurrent.futures.ThreadPoolExecutor(4) as pool:
        results = list(pool.map(lambda i: get(f'/?l2v={i}'), range(1000)))
    print('status:', dict(collections.Counter(s for s, _ in results)))
    print('via:', dict(collections.Counter(v for _, v in results)))
PY
python3 -I "$d/p.py"
rm -rf "$d"
echo DONE
