A=admin.47-236-66-47.sslip.io; U=user.47-236-66-47.sslip.io; L=license.47-236-66-47.sslip.io
for t in "$A /admin/" "$U /" "$L /" "$L /store/"; do set -- $t
  curl -s -m 10 --resolve $1:443:47.236.66.47 -o /dev/null -w "$1$2 code=%{http_code} verify=%{ssl_verify_result}\n" https://$1$2
done
systemctl is-active cdn-agent cdn-edge
