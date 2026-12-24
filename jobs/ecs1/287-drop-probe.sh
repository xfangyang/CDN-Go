#!/bin/sh
# read-only traffic check: same GETs to node 5 from another server, to compare connection drops
cat > /tmp/drop_probe.py <<'PY'
"""Many single-connection GETs to the test site through node 5; lists the ones the client saw fail."""
import concurrent.futures, http.client, sys, time

tag, total = sys.argv[1], int(sys.argv[2])


def one(i):
    start = time.time()
    try:
        h = http.client.HTTPConnection('47.237.130.143', 80, timeout=30)
        h.request('GET', f'/?{tag}={i}', headers={'Host': 'auto-test.pulsescdn.com'})
        r = h.getresponse()
        r.read()
        h.close()
        return i, str(r.status), time.time() - start
    except Exception as e:  # the point is to record what the client saw
        return i, type(e).__name__, time.time() - start


with concurrent.futures.ThreadPoolExecutor(4) as pool:
    results = list(pool.map(one, range(total)))
bad = [(i, what, round(took, 1)) for i, what, took in results if what != '200']
print(f'sent={total} ok={total - len(bad)} failed={len(bad)}')
print('failed:', bad[:20])
print(f'slowest={max(t for _, _, t in results):.1f}s')
PY
python3 -I /tmp/drop_probe.py drop2 2000
rm -f /tmp/drop_probe.py
echo DONE
