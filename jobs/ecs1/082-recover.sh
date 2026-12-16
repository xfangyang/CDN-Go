P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master"
$P -c "select id,section,key,length(secret_ciphertext) from cdn_setting where section='acme'" 2>&1
# TEST ONLY recovery: the ACME account secret was sealed with an AAD the startup secret maintenance rejects.
$P -c "delete from cdn_setting where id=73 and section='acme' and key like 'account:%'" 2>&1
systemctl restart cdn-s8-master-api cdn-s8-master-task
sleep 40
systemctl is-active cdn-s8-master-api cdn-s8-master-task
for D in admin.47-237-111-116.sslip.io user.47-237-111-116.sslip.io; do
  echo "== $D"; curl -s -m 10 -o /dev/null -w "code=%{http_code} verify=%{ssl_verify_result}\n" https://$D/
  echo | openssl s_client -connect 127.0.0.1:443 -servername $D 2>/dev/null | openssl x509 -noout -issuer -enddate 2>&1 | head -3
done
echo "== node comm 18443"; echo | openssl s_client -connect 127.0.0.1:18443 2>/dev/null | openssl x509 -noout -issuer 2>&1 | head -2
