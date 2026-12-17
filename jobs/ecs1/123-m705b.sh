export HOME=/root
. /etc/profile.d/cdn-go.sh
cd /opt/cdn-go-src && git pull -q && git log --oneline -1
cat > /root/m705b.sh <<'REL'
set -eu
export HOME=/root GOGC=20 GOFLAGS=-p=1
. /etc/profile.d/cdn-go.sh
cd /opt/cdn-go-src
V=0.8.3
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C agent build -tags=production -trimpath -ldflags="-s -w -X main.version=$V" -o /root/cdn-agent-$V ./cmd/cdn-agent
/root/cdn-agent-$V --version
go -C backend run ./tools/s8release -root /opt/cdn-go-s8/node-artifacts -from 0.8.2 -version $V -agent /root/cdn-agent-$V -key /opt/cdn-go-s8/license-test-only-release.pem
rm -f /root/cdn-agent-$V
sh scripts/s8/rebuild-master.sh
echo M705_DONE
REL
nohup sh /root/m705b.sh > /root/m705b.out 2>&1 &
sleep 5; cat /root/m705b.out
