# The master only accepts regular 0600 files (certbot's live/ entries are symlinks): copy them and renew via a deploy hook.
CONF=/opt/cdn-go-s8/master-configs/fixture.yaml
D=/opt/cdn-go-s8/portal-tls
mkdir -p $D && chmod 0700 $D
cat > /etc/letsencrypt/renewal-hooks/deploy/cdn-s8-portal.sh <<'HOOK'
#!/bin/sh
# S8 TEST ONLY: copy renewed portal certificate for the master (regular 0600 files) and restart it.
set -eu
L=/etc/letsencrypt/live/s8-portal; D=/opt/cdn-go-s8/portal-tls
umask 077
cp -L $L/fullchain.pem $D/fullchain.pem.new && cp -L $L/privkey.pem $D/privkey.pem.new
chmod 0600 $D/*.new && mv $D/fullchain.pem.new $D/fullchain.pem && mv $D/privkey.pem.new $D/privkey.pem
systemctl restart cdn-s8-master-api
HOOK
chmod 0755 /etc/letsencrypt/renewal-hooks/deploy/cdn-s8-portal.sh
L=/etc/letsencrypt/live/s8-portal; umask 077
cp -L $L/fullchain.pem $D/fullchain.pem && cp -L $L/privkey.pem $D/privkey.pem && chmod 0600 $D/*.pem
sed -i "64s#.*#  tls_cert_file: \"$D/fullchain.pem\"#;65s#.*#  tls_key_file: \"$D/privkey.pem\"#" $CONF
sed -n 64,65p $CONF
systemctl restart cdn-s8-master-api cdn-s8-master-task
sleep 45
systemctl is-active cdn-s8-master-api cdn-s8-master-task
journalctl -u cdn-s8-master-api --since "-1min" --no-pager | grep -iE "^.*Error" | tail -2 | cut -c1-200
for X in admin.47-237-111-116.sslip.io user.47-237-111-116.sslip.io; do
  echo "== $X"; curl -s -m 10 -o /dev/null -w "code=%{http_code} verify=%{ssl_verify_result}\n" https://$X/
  echo | openssl s_client -connect 127.0.0.1:443 -servername $X 2>/dev/null | openssl x509 -noout -issuer -enddate 2>&1 | head -3
done
echo "== node comm 18443"; echo | openssl s_client -connect 127.0.0.1:18443 2>/dev/null | openssl x509 -noout -issuer 2>&1 | head -2
