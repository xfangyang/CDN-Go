# owner approved: deploy the renamed licence centre (main f6e4a2e6), rollback to the previous binary if it does not start
export HOME=/root GOGC=20 GOFLAGS=-p=2
. /etc/profile.d/cdn-go.sh
set -u
S=/opt/cdn-go-s8
cd /opt/cdn-go-src && git fetch -q origin && git merge -q --ff-only f6e4a2e6 || { echo CHECKOUT_FAILED; exit 1; }
git log --oneline -1
systemctl list-units --no-legend "cdn-s8-license*" | awk "{print \$1, \$3, \$4}"
sh scripts/build.sh --prepare-web > $S/web-build.log 2>&1 || { tail -n 20 $S/web-build.log; echo WEB_FAILED; exit 1; }
CGO_ENABLED=0 go -C backend build -tags=production -trimpath -ldflags="-s -w" -o $S/bin/cdn-license.new ./app/license/service/cmd/server || { echo BUILD_FAILED; exit 1; }
cp -p $S/bin/cdn-license $S/bin/cdn-license.prev
chmod 0700 $S/bin/cdn-license.new && mv $S/bin/cdn-license.new $S/bin/cdn-license
systemctl restart cdn-s8-license-api
sleep 8
systemctl is-active cdn-s8-license-api
L=license.47-236-66-47.sslip.io
for p in /healthz / /seller/login; do curl -s -m 8 -o /dev/null -w "$p %{http_code}\n" --resolve $L:443:127.0.0.1 https://$L$p; done
if ! systemctl -q is-active cdn-s8-license-api; then echo ROLLBACK; cp -p $S/bin/cdn-license.prev $S/bin/cdn-license; systemctl reset-failed cdn-s8-license-api; systemctl restart cdn-s8-license-api; exit 1; fi
curl -s -m 8 --resolve $L:443:127.0.0.1 https://$L/ | grep -o "<title>[^<]*</title>"
echo DEPLOYLIC_DONE
