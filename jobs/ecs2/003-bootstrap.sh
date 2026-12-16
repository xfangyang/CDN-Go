umask 077
mkdir -p /root/cdn-bootstrap && chmod 700 /root/cdn-bootstrap
cat > /root/cdn-bootstrap/communication-ca.pem <<'PEM'
-----BEGIN CERTIFICATE-----
MIIBezCCASCgAwIBAgIIMa9shAK9ZO0wCgYIKoZIzj0EAwIwITEfMB0GA1UEAxMW
VEVTVCBPTkxZIFM4IG1hc3RlciBDQTAeFw0yNjEyMTYwNDQ3MTlaFw0yNzEyMTcw
NTQ3MTlaMCExHzAdBgNVBAMTFlRFU1QgT05MWSBTOCBtYXN0ZXIgQ0EwWTATBgcq
hkjOPQIBBggqhkjOPQMBBwNCAASuQ/0j4b2e6ImInY6uGvOOWKnfBkK1nDrBo6s+
0uoYQJyZuxu1um3Iyq1WN8+aBnPYcf0vQ7kcrbf0UEe6mKg4o0IwQDAOBgNVHQ8B
Af8EBAMCAQYwDwYDVR0TAQH/BAUwAwEB/zAdBgNVHQ4EFgQUZb69df23RyegspBm
gU+G6PJ60EcwCgYIKoZIzj0EAwIDSQAwRgIhAPgMEvq+H3a5AOc/hhAMvJvjzpA/
rNyqskPC1+obk8qJAiEAq7udsSEtKZBx9g2Nsyhg7ZPZwXb2dBuwPEbCWFNDaZM=
-----END CERTIFICATE-----
PEM
cat > /root/cdn-bootstrap/release-public.pem <<'PEM'
-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEAh3kCpti8rm7eNaC/yMzxacyRp57hhAOWdAKneDaVBDE=
-----END PUBLIC KEY-----
PEM
chmod 600 /root/cdn-bootstrap/*.pem
got=$(openssl x509 -in /root/cdn-bootstrap/communication-ca.pem -outform DER | sha256sum | cut -d ' ' -f1)
echo "CA sha256: $got"
[ "$got" = 7b3c9e3307459f96927a56dd6fa0ed4aa44e18043623435c083777e22d39b141 ] && echo CA_MATCH
curl -sS --noproxy '*' -m 10 -o /dev/null -w "master install.sh from node: %{http_code}\n" --cacert /root/cdn-bootstrap/communication-ca.pem https://172.31.192.1:18443/agent/install.sh
cat /etc/os-release | head -2; python3 --version; ldd --version | head -1; ss -ltn | grep -E ':(80|443)\b' || echo "80/443 free"
