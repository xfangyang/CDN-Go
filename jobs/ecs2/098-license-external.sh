U=https://admin.47-236-66-47.sslip.io:8081
for p in /healthz /; do
  curl -s -m 10 --resolve admin.47-236-66-47.sslip.io:8081:47.236.66.47 -o /tmp/l.out -w "$p code=%{http_code} verify=%{ssl_verify_result} bytes=%{size_download}\n" $U$p
done
grep -oiE '<title>[^<]*</title>' /tmp/l.out | head -1
