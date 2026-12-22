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
timeout 1500 go test -count=1 ./app/admin/service/internal/data/ ./app/admin/service/internal/biz/ 2>&1 | grep -E '^(FAIL|ok|panic)|--- FAIL|_test\.go:[0-9]+|\.go:[0-9]+:[0-9]+' | head -25 | cut -c1-200
command -v golangci-lint >/dev/null && timeout 600 golangci-lint run ./app/admin/service/internal/biz/ ./app/admin/service/internal/data/ 2>&1 | tail -8 | cut -c1-200
rm -rf "$d"
echo WIP_END
REL
: > /root/wip-test.out
nohup sh /root/wip-test.sh > /root/wip-test.out 2>&1 &
sleep 2
for i in $(seq 1 150); do grep -q WIP_END /root/wip-test.out && break; pgrep -f wip-test.sh >/dev/null || break; sleep 10; done
tail -n 30 /root/wip-test.out
