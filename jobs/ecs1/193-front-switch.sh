export HOME=/root; set -u
S=/opt/cdn-go-s8; CONF=$S/master-configs/fixture.yaml; D=$S/portal-tls; B=$S/backup
A=admin.47-236-66-47.sslip.io; U=user.47-236-66-47.sslip.io; L=license.47-236-66-47.sslip.io
LIVE=/etc/letsencrypt/live/s8-portal-3
[ -s $LIVE/fullchain.pem ] || { echo "NO CERT - nothing changed"; exit 1; }
[ -x $S/bin/s8front ] || { echo "NO BINARY - nothing changed"; exit 1; }
[ "$(grep -c '"0\.0\.0\.0:443"' $CONF)" = "1" ] || { echo "unexpected listener config, nothing changed"; exit 1; }
openssl x509 -in $LIVE/fullchain.pem -noout -ext subjectAltName | tail -1
umask 077; mkdir -p $B
cp -a $CONF $B/master-fixture.before-front.yaml; rm -rf $B/portal-tls; cp -a $D $B/portal-tls
cp -L $LIVE/fullchain.pem $D/fullchain.pem && cp -L $LIVE/privkey.pem $D/privkey.pem && chmod 0600 $D/*.pem
sed -i 's/"0\.0\.0\.0:443"/"127.0.0.2:443"/' $CONF
systemctl daemon-reload
systemctl reset-failed cdn-s8-master-api cdn-s8-master-task 2>/dev/null
systemctl restart cdn-s8-master-api cdn-s8-master-task
systemctl enable --now cdn-s8-front 2>&1 | tail -1
check() { curl -s -m 10 -o /dev/null -w "%{http_code}/%{ssl_verify_result}" --resolve $1:443:127.0.0.1 "https://$1$2"; }
for i in $(seq 1 20); do sleep 3; [ "$(check $A /admin/)" = "200/0" ] && break; done
r1=$(check $A /admin/); r2=$(check $U /); r3=$(check $L /healthz); r4=$(check $L /store/); r5=$(check $A /api/admin/v1/me)
echo "admin=$r1 user=$r2 license=$r3 store=$r4 admin-api-unauth=$r5"
systemctl is-active cdn-s8-front cdn-s8-master-api cdn-s8-master-task cdn-s8-license-api
if [ "$r1 $r2 $r3 $r4" != "200/0 200/0 200/0 200/0" ]; then
  echo ROLLBACK
  systemctl disable --now cdn-s8-front 2>&1 | tail -1
  cp -a $B/master-fixture.before-front.yaml $CONF; cp -a $B/portal-tls/*.pem $D/
  systemctl reset-failed cdn-s8-master-api cdn-s8-master-task 2>/dev/null
  systemctl restart cdn-s8-master-api cdn-s8-master-task
  for i in $(seq 1 20); do sleep 3; [ "$(check $A /admin/)" = "200/0" ] && break; done
  echo "after rollback admin=$(check $A /admin/) user=$(check $U /)"
  exit 1
fi
ss -ltn | awk '$4 ~ /:(443|80|7855|18443|8081)$/ {print $4}'
echo FRONT_DONE
