# read-only: check the served node installer on the node channel
set -u
S=/opt/cdn-go-s8
curl -sS --noproxy '*' --cacert $S/master-tls/test-only-ca.pem https://172.31.192.5:18443/agent/install.sh -o /root/install-check.sh -w "install.sh http=%{http_code}\n" || true
echo "rotate flag: $(grep -c -- '--rotate-release-key' /root/install-check.sh)"
echo "chinese steps: $(grep -c '\[2/6\]' /root/install-check.sh)"
rm -f /root/install-check.sh
echo CHECK_DONE
