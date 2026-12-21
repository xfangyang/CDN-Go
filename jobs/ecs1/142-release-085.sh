export HOME=/root GOGC=20 GOFLAGS=-p=1
. /etc/profile.d/cdn-go.sh
set -eu
S=/opt/cdn-go-s8
cd /opt/cdn-go-src && git pull -q && git log --oneline -1
V=0.8.5
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C agent build -tags=production -trimpath -ldflags="-s -w -X main.version=$V" -o /root/cdn-agent-$V ./cmd/cdn-agent
/root/cdn-agent-$V --version
go -C backend run ./tools/s8release -root $S/node-artifacts -from 0.8.4 -version $V -agent /root/cdn-agent-$V -key $S/license-test-only-release.pem
rm -f /root/cdn-agent-$V
systemctl restart cdn-s8-master-api cdn-s8-master-task
sleep 5; systemctl is-active cdn-s8-master-api cdn-s8-master-task cdn-s8-license-api
ls $S/node-artifacts
echo RELEASE085_DONE
