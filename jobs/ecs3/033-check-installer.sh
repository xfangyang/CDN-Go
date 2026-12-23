# read-only: check the served node installer and recent task errors
set -u
B=admin.8-219-112-231.sslip.io
S=/opt/cdn-go-s8
curl -sS --noproxy '*' --cacert $S/master-tls/test-only-ca.pem --resolve $B:443:127.0.0.1 https://$B/agent/install.sh -o /root/install-check.sh -w "install.sh http=%{http_code}\n" || true
echo "rotate flag: $(grep -c -- '--rotate-release-key' /root/install-check.sh)"
echo "chinese steps: $(grep -c '\[2/6\]' /root/install-check.sh)"
rm -f /root/install-check.sh
journalctl -u cdn-s8-master-task --since "-20 min" --no-pager | grep -E "level=(WARN|ERROR)|WARN|ERROR" | sed -E 's/[A-Za-z0-9_+=-]{32,}/<masked>/g' | cut -c1-220 | tail -12
echo CHECK_DONE
