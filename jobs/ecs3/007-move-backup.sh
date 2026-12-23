#!/bin/sh
# the backup made by job 005 must not live in the config directory
S=/opt/cdn-go-s8; D1=admin.8-219-112-231.sslip.io; D2=user.8-219-112-231.sslip.io
mkdir -p -m 0700 $S/backup && mv $S/master-configs/fixture.yaml.bak-testca $S/backup/master-fixture.before-le.yaml
systemctl reset-failed cdn-s8-master-api cdn-s8-master-task 2>/dev/null
systemctl restart cdn-s8-master-api cdn-s8-master-task
for i in $(seq 1 30); do sleep 3; curl -sf -m 5 -o /dev/null --resolve $D1:443:127.0.0.1 https://$D1/admin/ && break; done
sleep 10
systemctl is-active cdn-s8-master-api cdn-s8-master-task
for X in $D1/admin/ $D2/; do curl -s -m 10 -o /dev/null -w "$X code=%{http_code} verify=%{ssl_verify_result}\n" --resolve ${X%%/*}:443:127.0.0.1 https://$X; done
ss -ltn | awk 'NR>1 {print $4}' | tr '\n' ' '; echo
echo MOVE_DONE
