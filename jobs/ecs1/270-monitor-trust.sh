#!/bin/sh
# place the two PUBLIC trust files for the monitor point installer; changes nothing else
set -eu
umask 077
[ ! -e /opt/cdn-go/monitor ] || { echo "monitor already present"; exit 1; }
mkdir -p /etc/cdn-monitor/trust
cat > /etc/cdn-monitor/trust/master-ca.pem <<'PEM'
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
cat > /etc/cdn-monitor/trust/release.pem <<'PEM'
-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEAOtrd63GS79ulsyWuxSsiAsBuBDFtAu0MeAKuM85fD8M=
-----END PUBLIC KEY-----
PEM
chmod 0600 /etc/cdn-monitor/trust/master-ca.pem /etc/cdn-monitor/trust/release.pem
openssl x509 -in /etc/cdn-monitor/trust/master-ca.pem -outform DER | openssl dgst -sha256 | awk '{print "ca sha256 starts", substr($NF,1,12)}'
ls -l /etc/cdn-monitor/trust | awk 'NR>1{print $1, $NF}'
echo TRUST_PLACED
