# Owner asked (2026-12-22): make the licensing/store portal reachable like the master portals.
export HOME=/root GOGC=20 GOFLAGS=-p=2
. /etc/profile.d/cdn-go.sh
set -eu
S=/opt/cdn-go-s8
cd /opt/cdn-go-src && git pull -q && git log --oneline -1
CGO_ENABLED=0 go -C backend build -trimpath -ldflags="-s -w" -o $S/bin/s8-license-proxy ./tools/s8licenseproxy
cat > /etc/systemd/system/cdn-s8-license-portal.service <<UNIT
[Unit]
Description=CDN-Go S8 public TLS front for the license center (TEST ONLY)
After=network-online.target cdn-s8-license-api.service
[Service]
ExecStart=$S/bin/s8-license-proxy -listen :8081 -upstream https://127.0.0.1:7855 -upstream-ca $S/license-tls/test-only-ca.pem -cert $S/portal-tls/fullchain.pem -key $S/portal-tls/privkey.pem
Restart=always
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
[Install]
WantedBy=multi-user.target
UNIT
# the old S9 test origin on 8081 (our own unit, no site uses it) gives up the port
systemctl disable --now cdn-s9-origin 2>&1 | tail -1
pkill -f 'http.server 8443' || true
systemctl daemon-reload && systemctl enable --now cdn-s8-license-portal 2>&1 | tail -1
sleep 3
systemctl is-active cdn-s8-license-portal cdn-s8-license-api cdn-s8-master-api
curl -s -m 8 -o /dev/null -w "healthz code=%{http_code} verify=%{ssl_verify_result}\n" --resolve admin.47-236-66-47.sslip.io:8081:127.0.0.1 https://admin.47-236-66-47.sslip.io:8081/healthz
