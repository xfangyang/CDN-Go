#!/bin/sh
# place the PUBLIC trust files of the new master and check the node can reach it
set -u
umask 077; d=/root/cdn-bootstrap; mkdir -p $d; chmod 700 $d
cat > $d/communication-ca.pem <<'PEM'
-----BEGIN CERTIFICATE-----
MIIBejCCASCgAwIBAgIIIc7oVZ5HVrYwCgYIKoZIzj0EAwIwITEfMB0GA1UEAxMW
VEVTVCBPTkxZIFM4IG1hc3RlciBDQTAeFw0yNjEyMjMwNDU1MDVaFw0yNzEyMjQw
NTU1MDVaMCExHzAdBgNVBAMTFlRFU1QgT05MWSBTOCBtYXN0ZXIgQ0EwWTATBgcq
hkjOPQIBBggqhkjOPQMBBwNCAATpHw8JVcLvcYUIGaExNC7mSAoHBqPHI9CniHod
lTyh48H8rrV+7IyOyFDBQ3kmAV78fcsH4cwlardwGSH/Em1Ao0IwQDAOBgNVHQ8B
Af8EBAMCAQYwDwYDVR0TAQH/BAUwAwEB/zAdBgNVHQ4EFgQUgvLHzZozAM+BdPsV
EBAD7xING9AwCgYIKoZIzj0EAwIDSAAwRQIgBnvZ8F408e0B1eNWCPQVUhaJBXA7
xU23EpNpLVAkP4kCIQCqgYteTvWaM9OzTMr9rYWa1tmM9MzrrDxGLBCghRqKPw==
-----END CERTIFICATE-----
PEM
cat > $d/release-public.pem <<'PEM'
-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEA0j8fHw6WdMxdTNaD3GU1atplhMiX+MLDtTfjl4HfwB4=
-----END PUBLIC KEY-----
PEM
chmod 600 $d/*.pem
got=$(openssl x509 -in $d/communication-ca.pem -outform DER | sha256sum | cut -d ' ' -f1)
[ "$got" = "c8522c7cf6e70d0541b956e145e82feb5e56fbefa592c6c5ea679944a36f4737" ] && echo CA_MATCH || echo CA_MISMATCH
openssl pkey -pubin -in $d/release-public.pem -noout && echo KEY_OK
curl -sS --noproxy '*' -m 10 -o /dev/null -w "install.sh from master: %{http_code}\n" --cacert $d/communication-ca.pem https://172.31.192.5:18443/agent/install.sh
timeout 5 sh -c 'exec 3<>/dev/null' ; curl -sk -m 8 -o /dev/null -w "master ES port: %{http_code}\n" https://172.31.192.5:9200/
python3 --version; ss -ltn | grep -E ':(80|443)\b' || echo "80/443 free"
echo TRUST_PLACED
