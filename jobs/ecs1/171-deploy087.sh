export HOME=/root
cat > /root/deploy087.sh <<'REL'
set -eu
export HOME=/root GOGC=50 GOFLAGS=-p=2
. /etc/profile.d/cdn-go.sh
S=/opt/cdn-go-s8
cd /opt/cdn-go-src && git pull -q && git log --oneline -1
V=0.8.7
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C agent build -tags=production -trimpath -ldflags="-s -w -X main.version=$V" -o /root/cdn-agent-$V ./cmd/cdn-agent
go -C backend run ./tools/s8release -root $S/node-artifacts -from 0.8.6 -version $V -agent /root/cdn-agent-$V -key $S/license-test-only-release.pem
rm -f /root/cdn-agent-$V
sh scripts/s8/rebuild-master.sh
systemctl is-active cdn-s8-master-api cdn-s8-master-task cdn-s8-license-api
echo DEPLOY087_DONE
REL
: > /root/deploy087.out
nohup sh /root/deploy087.sh > /root/deploy087.out 2>&1 &
sleep 2
for i in $(seq 1 50); do grep -q DEPLOY087_DONE /root/deploy087.out && break; pgrep -f deploy087.sh >/dev/null || break; sleep 10; done
tail -n 6 /root/deploy087.out | cut -c1-200
