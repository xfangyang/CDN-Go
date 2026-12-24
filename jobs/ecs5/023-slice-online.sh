#!/bin/sh
# read-only apart from a few GETs to the demo site: is the slice rule really slicing on this node
conf=$(grep -rlE "slice 1m;" /opt/cdn-go/edge 2>/dev/null | head -3)
echo "config with 'slice 1m': ${conf:-none}" | sed -E 's/[A-Za-z0-9_+=-]{40,}/<masked>/g'
u="/?slicecheck=$(date +%s)"
for i in 1 2; do curl -sk -o /tmp/slice.body -D - --resolve demo.pulsescdn.com:443:127.0.0.1 "https://demo.pulsescdn.com$u" | grep -iE "^HTTP|x-cache|content-length" | tr -d '\r' | tr '\n' ' '; echo " bytes=$(wc -c < /tmp/slice.body)"; sleep 1; done
curl -sk -o /dev/null -w "range request code=%{http_code} bytes=%{size_download}\n" -H "Range: bytes=0-9" --resolve demo.pulsescdn.com:443:127.0.0.1 "https://demo.pulsescdn.com$u"
rm -f /tmp/slice.body
echo "cache keys for this url:"
grep -rahs "slicecheck=" /var/cache/cdn-go* | grep -a "^KEY: " | head -3 | sed -E 's/[A-Za-z0-9_+=-]{40,}/<masked>/g' | cut -c1-220
echo DONE
