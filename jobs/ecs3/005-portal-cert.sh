#!/bin/sh
# public Let's Encrypt certificate for the two portal domains of the new master (one attempt, no retry).
# Node communication TLS (18443) keeps the pinned private CA.
set -u
export HOME=/root
S=/opt/cdn-go-s8; CONF=$S/master-configs/fixture.yaml; D=$S/portal-tls
D1=admin.8-219-112-231.sslip.io; D2=user.8-219-112-231.sslip.io
cp -n $CONF $CONF.bak-testca
certbot certonly --standalone --non-interactive --agree-tos --register-unsafely-without-email \
  --cert-name s8-portal -d $D1 -d $D2 \
  --pre-hook "systemctl stop cdn-s8-master-api" --post-hook "systemctl start cdn-s8-master-api" 2>&1 | tail -12
systemctl start cdn-s8-master-api
L=/etc/letsencrypt/live/s8-portal
[ -s $L/fullchain.pem ] || { echo "NO CERT ISSUED - configuration left unchanged"; exit 1; }
mkdir -p /etc/letsencrypt/renewal-hooks/deploy
cat > /etc/letsencrypt/renewal-hooks/deploy/cdn-s8-portal.sh <<'HOOK'
#!/bin/sh
# TEST ONLY: copy the renewed portal certificate for the master and restart it.
set -eu
case "$RENEWED_LINEAGE" in *s8-portal) ;; *) exit 0;; esac
umask 077
D=/opt/cdn-go-s8/portal-tls
cp -L "$RENEWED_LINEAGE/fullchain.pem" $D/fullchain.pem && cp -L "$RENEWED_LINEAGE/privkey.pem" $D/privkey.pem
systemctl restart cdn-s8-master-api
HOOK
chmod 0755 /etc/letsencrypt/renewal-hooks/deploy/cdn-s8-portal.sh
umask 077; mkdir -p $D
cp -L $L/fullchain.pem $D/fullchain.pem && cp -L $L/privkey.pem $D/privkey.pem && chmod 0600 $D/*.pem
sed -i "s#^  tls_cert_file: .*#  tls_cert_file: \"$D/fullchain.pem\"#;s#^  tls_key_file: .*#  tls_key_file: \"$D/privkey.pem\"#" $CONF
grep -E '^  (admin_domain|user_domain|tls_cert_file):' $CONF
systemctl restart cdn-s8-master-api cdn-s8-master-task
for i in $(seq 1 30); do sleep 3; curl -sf -m 5 -o /dev/null --resolve $D1:443:127.0.0.1 https://$D1/admin/ && break; done
systemctl is-active cdn-s8-master-api cdn-s8-master-task
for X in $D1/admin/ $D2/; do curl -s -m 10 -o /dev/null -w "$X code=%{http_code} verify=%{ssl_verify_result}\n" --resolve ${X%%/*}:443:127.0.0.1 https://$X; done
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -Atc "select 'license_id='||license_id||' blocked='||coalesce(blocked_reason,'') from cdn_license_runtime"
docker ps --format '{{.Names}} {{.Status}}'; free -h | head -3; df -h / | tail -1
echo CERT_DONE
