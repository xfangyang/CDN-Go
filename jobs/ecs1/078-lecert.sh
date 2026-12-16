# S8: public Let's Encrypt certificate for the two portal domains (browsers refuse the TEST ONLY CA).
# Only the portal listener switches; the node communication TLS (18443) keeps the pinned test CA.
export DEBIAN_FRONTEND=noninteractive
CONF=/opt/cdn-go-s8/master-configs/fixture.yaml
D1=admin.47-237-111-116.sslip.io; D2=user.47-237-111-116.sslip.io
apt-get install -y -q certbot >/dev/null 2>&1; certbot --version
cp -n $CONF $CONF.bak-testca
certbot certonly --standalone --non-interactive --agree-tos --register-unsafely-without-email \
  --cert-name s8-portal -d $D1 -d $D2 \
  --pre-hook "systemctl stop cdn-s8-master-api" --post-hook "systemctl start cdn-s8-master-api" 2>&1 | tail -15
systemctl start cdn-s8-master-api
L=/etc/letsencrypt/live/s8-portal
if [ -s $L/fullchain.pem ]; then
  sed -i "64s#.*#  tls_cert_file: \"$L/fullchain.pem\"#;65s#.*#  tls_key_file: \"$L/privkey.pem\"#" $CONF
  sed -n 64,65p $CONF
  systemctl restart cdn-s8-master-api
  sleep 8; systemctl is-active cdn-s8-master-api
  echo | openssl s_client -connect 127.0.0.1:443 -servername $D1 2>/dev/null | openssl x509 -noout -issuer -dates -ext subjectAltName 2>&1 | head -6
else
  echo "NO CERT ISSUED"
fi
