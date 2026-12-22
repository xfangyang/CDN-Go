# Owner asked (2026-12-22): the licensing/store portal must be reachable like the master portals (port 443).
export HOME=/root GOGC=20 GOFLAGS=-p=2
. /etc/profile.d/cdn-go.sh
set -u
S=/opt/cdn-go-s8; CONF=$S/master-configs/fixture.yaml; D=$S/portal-tls
A=admin.47-236-66-47.sslip.io; U=user.47-236-66-47.sslip.io; L=license.47-236-66-47.sslip.io
cd /opt/cdn-go-src && git pull -q && git log --oneline -1
CGO_ENABLED=0 go -C backend build -trimpath -ldflags="-s -w" -o $S/bin/s8front ./tools/s8front || { echo BUILD_FAILED; exit 1; }
[ "$(grep -c '"0\.0\.0\.0:443"' $CONF)" = "1" ] || { echo "unexpected listener config, nothing changed"; exit 1; }
# one certificate order for the three names, no retry loop
certbot certonly --standalone --non-interactive --agree-tos --register-unsafely-without-email \
  --cert-name s8-portal-3 -d $A -d $U -d $L \
  --pre-hook "systemctl stop cdn-s8-master-api" --post-hook "systemctl start cdn-s8-master-api" 2>&1 | tail -6
systemctl start cdn-s8-master-api
LIVE=/etc/letsencrypt/live/s8-portal-3
[ -s $LIVE/fullchain.pem ] || { echo "NO CERT ISSUED - nothing changed"; exit 1; }
cp -a $D $D.bak-front; cp -a $CONF $CONF.bak-front
cat > /etc/letsencrypt/renewal-hooks/deploy/cdn-s8-portal.sh <<'HOOK'
#!/bin/sh
# S8 TEST ONLY: copy the renewed portal certificate (regular 0600 files); the front reloads by itself.
set -eu
case "$RENEWED_LINEAGE" in *s8-portal-3) ;; *) exit 0;; esac
D=/opt/cdn-go-s8/portal-tls
umask 077
cp -L "$RENEWED_LINEAGE/fullchain.pem" $D/fullchain.pem.new && cp -L "$RENEWED_LINEAGE/privkey.pem" $D/privkey.pem.new
chmod 0600 $D/*.new && mv $D/fullchain.pem.new $D/fullchain.pem && mv $D/privkey.pem.new $D/privkey.pem
systemctl restart cdn-s8-master-api
HOOK
chmod 0755 /etc/letsencrypt/renewal-hooks/deploy/cdn-s8-portal.sh
umask 077; cp -L $LIVE/fullchain.pem $D/fullchain.pem && cp -L $LIVE/privkey.pem $D/privkey.pem && chmod 0600 $D/*.pem
IP=$(ip -4 route get 1.1.1.1 | sed -n 's/.* src \([0-9.]*\).*/\1/p')
cat > /etc/systemd/system/cdn-s8-front.service <<UNIT
[Unit]
Description=CDN-Go S8 portal front on 443 (TEST ONLY)
After=network-online.target cdn-s8-master-api.service cdn-s8-license-api.service
[Service]
ExecStart=$S/bin/s8front -listen $IP:443,127.0.0.1:443 -cert $D/fullchain.pem -key $D/privkey.pem -admin-host $A -user-host $U -license-host $L -license-ca $S/license-tls/test-only-ca.pem
Restart=always
RestartSec=2
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
[Install]
WantedBy=multi-user.target
UNIT
systemctl disable --now cdn-s8-license-portal 2>&1 | tail -1; rm -f /etc/systemd/system/cdn-s8-license-portal.service $S/bin/s8-license-proxy
sed -i 's/"0\.0\.0\.0:443"/"127.0.0.2:443"/' $CONF
systemctl daemon-reload
systemctl restart cdn-s8-master-api cdn-s8-master-task
systemctl enable --now cdn-s8-front 2>&1 | tail -1
sleep 12
check() { curl -s -m 10 -o /dev/null -w "%{http_code}/%{ssl_verify_result}" --resolve $1:443:127.0.0.1 "https://$1$2"; }
r1=$(check $A /admin/); r2=$(check $U /); r3=$(check $L /healthz); r4=$(check $L /store/); r5=$(check $A /api/admin/v1/me)
echo "admin=$r1 user=$r2 license=$r3 store=$r4 admin-api-unauth=$r5"
systemctl is-active cdn-s8-front cdn-s8-master-api cdn-s8-master-task cdn-s8-license-api
if [ "$r1 $r2 $r3 $r4 $r5" != "200/0 200/0 200/0 200/0 401/0" ]; then
  echo ROLLBACK
  journalctl -u cdn-s8-front -u cdn-s8-master-api --since "-1min" --no-pager | grep -iE "error|fail|refused" | tail -5 | cut -c1-200
  systemctl disable --now cdn-s8-front; cp -a $CONF.bak-front $CONF
  systemctl restart cdn-s8-master-api cdn-s8-master-task; sleep 8
  echo "after rollback admin=$(check $A /admin/)"
  exit 1
fi
echo FRONT_DONE
