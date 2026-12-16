cd /opt/cdn-go-s8/node-bootstrap
echo ---CA; cat communication-ca.pem; echo ---PUB; cat release-public.pem; echo ---END
cat communication-ca.sha256
ss -ltn | grep -E ':(80|443|18443)\b'
curl -sS --noproxy '*' -o /dev/null -w "install.sh via private ip: %{http_code}\n" --cacert communication-ca.pem https://172.31.192.1:18443/agent/install.sh
