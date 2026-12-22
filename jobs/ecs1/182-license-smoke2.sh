B=https://127.0.0.1:7855
for p in / /healthz /readyz /api/license/v1/health /admin/ /store/ /shop/; do
  printf '%s -> ' "$p"; curl -sk -m 5 -o /tmp/lic.out -w '%{http_code} %{content_type} %{size_download}B' "$B$p"; echo
done
echo --- index title
curl -sk -m 5 "$B/" | grep -oiE '<title>[^<]*</title>' | head -2
echo --- cdn-license journal errors last 30m
journalctl -u cdn-s8-license-api --since "-30min" --no-pager 2>/dev/null | grep -ciE "error|panic" 
journalctl -u cdn-s8-license-api --since "-30min" --no-pager 2>/dev/null | tail -3 | cut -c1-200
