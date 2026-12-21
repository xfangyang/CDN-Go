S=/opt/cdn-go-s8
echo "--- files mentioning old domain/IP (names only)"
grep -rIl -E '47-237-111-116|47\.237\.111\.116' $S 2>/dev/null | grep -v -E 'node-artifacts|/cache/|\.log$' | head -20
echo "--- lines (sslip/IP only)"
grep -rIh -E 'sslip|47\.237\.111\.116' $S/master-configs $S/cdn-s8-master-api.env $S/cdn-s8-master-task.env $S/license-configs 2>/dev/null | sed -E 's/(password|secret|token|key)[^,]*/\1=<hidden>/Ig' | cut -c1-200 | head -20
echo "--- tls dirs"; ls -l $S/portal-tls $S/master-tls 2>/dev/null
echo "--- cert SANs"
for c in $S/portal-tls/*.pem $S/master-tls/*.pem; do case $c in *key*) continue;; esac; echo $c; openssl x509 -in $c -noout -ext subjectAltName 2>/dev/null | tail -n +2 | cut -c1-200; done
echo "--- DB: domains/IPs"
sudo -u postgres psql -At cdn_master -c "select id,name,ips from cdn_node" 2>&1 | head -5 | cut -c1-200
echo done
