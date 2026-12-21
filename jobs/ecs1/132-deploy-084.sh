export HOME=/root
. /etc/profile.d/cdn-go.sh
cat > /root/deploy084.sh <<'REL'
set -eu
export HOME=/root GOGC=20 GOFLAGS=-p=1
. /etc/profile.d/cdn-go.sh
S=/opt/cdn-go-s8
cd /opt/cdn-go-src
echo "[1/5] pull"; git pull -q; git log --oneline -1
V=0.8.4
echo "[2/5] agent $V"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C agent build -tags=production -trimpath -ldflags="-s -w -X main.version=$V" -o /root/cdn-agent-$V ./cmd/cdn-agent
/root/cdn-agent-$V --version
go -C backend run ./tools/s8release -root $S/node-artifacts -from 0.8.3 -version $V -agent /root/cdn-agent-$V -key $S/license-test-only-release.pem
rm -f /root/cdn-agent-$V
echo "[3/5] master (frontend + build + migrate + restart)"
sh scripts/s8/rebuild-master.sh
echo "[4/5] license center"
tmp=$(mktemp $S/bin/.cdn-license.XXXXXX)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C backend build -tags=production -trimpath -ldflags='-s -w' -o "$tmp" ./app/license/service/cmd/server
chmod 0700 "$tmp"; mv "$tmp" $S/bin/cdn-license
set -a; . $S/cdn-s8-license-api.env; set +a
$S/bin/cdn-license migrate --conf $S/license-configs
systemctl restart cdn-s8-license-api
sleep 3
echo "[5/5] status"; systemctl is-active cdn-s8-license-api cdn-s8-master-api cdn-s8-master-task
df -h / | tail -1
echo DEPLOY084_DONE
REL
nohup sh /root/deploy084.sh > /root/deploy084.out 2>&1 &
sleep 5; cat /root/deploy084.out
