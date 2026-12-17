export HOME=/root
. /etc/profile.d/cdn-go.sh
cd /opt/cdn-go-src && git pull -q && git log --oneline -1
ls /opt/cdn-go-s8/node-artifacts; cat /opt/cdn-go-s8/node-artifacts/catalog.json | cut -c1-300; echo
cat > /root/release.sh <<'REL'
set -eu
export HOME=/root GOGC=20 GOFLAGS=-p=1
. /etc/profile.d/cdn-go.sh
cd /opt/cdn-go-src
V=0.8.1
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C agent build -tags=production -trimpath -ldflags="-s -w -X main.version=$V" -o /root/cdn-agent-$V ./cmd/cdn-agent
/root/cdn-agent-$V --version
go -C backend run ./tools/s8release -root /opt/cdn-go-s8/node-artifacts -from 0.8.0 -version $V -agent /root/cdn-agent-$V -key /opt/cdn-go-s8/license-test-only-release.pem
rm -f /root/cdn-agent-$V
systemctl restart cdn-s8-master-api cdn-s8-master-task
echo RELEASE_DONE
REL
nohup sh /root/release.sh > /root/release.out 2>&1 &
sleep 60; cat /root/release.out
