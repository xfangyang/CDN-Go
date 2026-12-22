# run tests for an uncommitted change on the server (the dev machine runs out of memory compiling this package)
export HOME=/root
cat > /root/wip-test.sh <<'REL'
set -u
export HOME=/root
. /etc/profile.d/cdn-go.sh
d=$(mktemp -d /tmp/cdn-wip.XXXXXX)
git clone -q /opt/cdn-go-src "$d/src" && cd "$d/src" && git -C /opt/cdn-go-src log --oneline -1
base64 -d <<'P' | gunzip | git apply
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
P
git diff --stat | tail -1
cd backend
timeout 1500 go test -count=1 -run 'M206|M401|M402|License' ./app/admin/service/internal/data/ 2>&1 | grep -vE '^(time=|level=|DEBUG|INFO|WARN|20[0-9]{2}[-/])' | grep -E '^(FAIL|ok|panic)|--- FAIL|Error|expected|actual|\.go:[0-9]+' | head -30 | cut -c1-200
command -v golangci-lint >/dev/null && timeout 600 golangci-lint run ./app/admin/service/internal/biz/ ./app/admin/service/internal/data/ 2>&1 | tail -8 | cut -c1-200
rm -rf "$d"
echo WIP_END
REL
: > /root/wip-test.out
nohup sh /root/wip-test.sh > /root/wip-test.out 2>&1 &
sleep 2
for i in $(seq 1 150); do grep -q WIP_END /root/wip-test.out && break; pgrep -f wip-test.sh >/dev/null || break; sleep 10; done
tail -n 30 /root/wip-test.out
