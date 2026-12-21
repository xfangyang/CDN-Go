# 公网 IP 变更：管理端/用户端域名改为新 IP 的 sslip.io，并申请一次 Let's Encrypt 证书（只试一次，不循环）。
CONF=/opt/cdn-go-s8/master-configs/fixture.yaml
D=/opt/cdn-go-s8/portal-tls
D1=admin.47-236-66-47.sslip.io; D2=user.47-236-66-47.sslip.io
cp -n $CONF $CONF.bak-oldip
certbot certonly --standalone --non-interactive --agree-tos --register-unsafely-without-email \
  --cert-name s8-portal-2 -d $D1 -d $D2 \
  --pre-hook "systemctl stop cdn-s8-master-api" --post-hook "systemctl start cdn-s8-master-api" 2>&1 | tail -12
systemctl start cdn-s8-master-api
L=/etc/letsencrypt/live/s8-portal-2
if [ -s $L/fullchain.pem ]; then
  umask 077
  cat > /etc/letsencrypt/renewal-hooks/deploy/cdn-s8-portal.sh <<'HOOK'
#!/bin/sh
# S8 TEST ONLY: copy renewed portal certificate for the master (regular 0600 files) and restart it.
set -eu
case "$RENEWED_LINEAGE" in *s8-portal-2) ;; *) exit 0;; esac
L=$RENEWED_LINEAGE; D=/opt/cdn-go-s8/portal-tls
umask 077
cp -L $L/fullchain.pem $D/fullchain.pem.new && cp -L $L/privkey.pem $D/privkey.pem.new
chmod 0600 $D/*.new && mv $D/fullchain.pem.new $D/fullchain.pem && mv $D/privkey.pem.new $D/privkey.pem
systemctl restart cdn-s8-master-api
HOOK
  chmod 0755 /etc/letsencrypt/renewal-hooks/deploy/cdn-s8-portal.sh
  cp -L $L/fullchain.pem $D/fullchain.pem && cp -L $L/privkey.pem $D/privkey.pem && chmod 0600 $D/*.pem
  sed -i 's/47-237-111-116/47-236-66-47/g' $CONF
  grep -n -E 'admin_domain|user_domain' $CONF | cut -c1-120
  systemctl restart cdn-s8-master-api cdn-s8-master-task
  sleep 20
  systemctl is-active cdn-s8-master-api cdn-s8-master-task
  for X in $D1 $D2; do echo "== $X"; curl -s -m 10 -o /dev/null -w "code=%{http_code} verify=%{ssl_verify_result}\n" --resolve $X:443:127.0.0.1 https://$X/; done
  echo | openssl s_client -connect 127.0.0.1:443 -servername $D1 2>/dev/null | openssl x509 -noout -issuer -enddate 2>&1 | head -3
else
  echo "NO CERT ISSUED - configuration left unchanged"
fi
echo done
