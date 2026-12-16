systemctl is-active cdn-s8-master-api cdn-s8-master-task
for D in admin.47-237-111-116.sslip.io user.47-237-111-116.sslip.io; do
  echo "== $D"; curl -s -m 10 -o /dev/null -w "code=%{http_code} verify=%{ssl_verify_result}\n" https://$D/ 
  echo | openssl s_client -connect 127.0.0.1:443 -servername $D 2>/dev/null | openssl x509 -noout -issuer -enddate 2>&1 | head -3
done
echo "== node comm 18443 still test CA"; echo | openssl s_client -connect 127.0.0.1:18443 2>/dev/null | openssl x509 -noout -issuer 2>&1 | head -2
journalctl -u cdn-s8-master-api --since "-3min" --no-pager | grep -i "tls\|error" | grep -v "level=INFO" | tail -3 | cut -c1-220
