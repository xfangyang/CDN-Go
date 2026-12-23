#!/bin/sh
# write the monitor install command (public values only) and check the download
set -eu
umask 077
cat > /root/install-monitor.sh <<'SCRIPT'
#!/bin/bash
set -eu
CA_FILE=/etc/cdn-monitor/trust/master-ca.pem
RELEASE_KEY_FILE=/etc/cdn-monitor/trust/release.pem
CA_SHA=c8522c7cf6e70d0541b956e145e82feb5e56fbefa592c6c5ea679944a36f4737
SCRIPT_SHA=448647cf3408b90cc24867d6724c2537d9dd835552a12407926b52915de02e9e
KEY_SHA=f44a1e4f3d3ddeaf9c31ac4b5abd41838b41a33489d9d2576e2ab3117bef9767
MASTER=https://172.31.192.5:18443
test "$(openssl x509 -in "$CA_FILE" -outform DER | openssl dgst -sha256 | awk '{print $NF}')" = "$CA_SHA"
INSTALL_SCRIPT=$(mktemp)
trap 'rm -f "$INSTALL_SCRIPT"; unset CDN_MONITOR_INSTALL_TOKEN' EXIT
curl --fail --silent --show-error --cacert "$CA_FILE" --output "$INSTALL_SCRIPT" "$MASTER/monitor/install.sh"
test "$(openssl dgst -sha256 "$INSTALL_SCRIPT" | awk '{print $NF}')" = "$SCRIPT_SHA"
[ "${1:-}" != --check ] || { echo CHECK_OK; exit 0; }
read -r -s -p '安装令牌: ' CDN_MONITOR_INSTALL_TOKEN
printf '\n'
export CDN_MONITOR_INSTALL_TOKEN
sh "$INSTALL_SCRIPT" --master-url "$MASTER" --ca-file "$CA_FILE" --ca-sha256 "$CA_SHA" --release-public-key-file "$RELEASE_KEY_FILE" --release-public-key-sha256 "$KEY_SHA" --version 0.8.0
SCRIPT
chmod 0700 /root/install-monitor.sh
bash /root/install-monitor.sh --check
echo WRITTEN
