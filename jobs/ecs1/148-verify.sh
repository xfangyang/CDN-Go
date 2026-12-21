systemctl is-active cdn-s8-master-api cdn-s8-master-task cdn-s8-license-api
for X in admin.47-236-66-47.sslip.io user.47-236-66-47.sslip.io; do echo "== $X"; curl -s -m 10 -o /dev/null -w "code=%{http_code} verify=%{ssl_verify_result}\n" --resolve $X:443:127.0.0.1 https://$X/; done
echo | openssl s_client -connect 127.0.0.1:443 -servername admin.47-236-66-47.sslip.io 2>/dev/null | openssl x509 -noout -issuer -enddate -ext subjectAltName 2>&1 | head -5
echo done
