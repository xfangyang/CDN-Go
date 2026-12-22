# CC publish fix: integration tests for an uncommitted change, on a throwaway empty database
export HOME=/root
cat > /root/wip-test.sh <<'REL'
set -u
export HOME=/root
. /etc/profile.d/cdn-go.sh
d=$(mktemp -d /tmp/cdn-wip.XXXXXX)
git clone -q /opt/cdn-go-src "$d/src" && cd "$d/src" && git log --oneline -1
base64 -d <<'P' | gunzip | git apply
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
P
git diff --stat | tail -1
image=$(docker inspect -f '{{.Config.Image}}' cdn-s8-postgres)
docker run -d --rm --name cdn-wip-pg -e POSTGRES_HOST_AUTH_METHOD=trust -p 127.0.0.1:55439:5432 "$image" >/dev/null
for i in $(seq 1 30); do docker exec cdn-wip-pg pg_isready -q -h 127.0.0.1 && break; sleep 2; done
cd backend
CDN_TEST_POSTGRES_ADMIN_URL='postgres://postgres@127.0.0.1:55439/postgres?sslmode=disable' \
  timeout 1700 go test -tags=integration -p 1 -count=1 -run 'M701|M703|M705|RCC0' ./app/admin/service/internal/data/ 2>&1 |
  grep -vE '^(time=|level=|DEBUG|INFO|WARN|20[0-9]{2}[-/])' | grep -E '^(FAIL|ok|panic)|--- (FAIL|PASS|SKIP)|_test.go:[0-9]+|Error Trace|Error:|expected|actual|Messages' | grep -v PASS | head -30
docker rm -f cdn-wip-pg >/dev/null
rm -rf "$d"
echo WIP_END
REL
: > /root/wip-test.out
nohup sh /root/wip-test.sh > /root/wip-test.out 2>&1 &
sleep 2
for i in $(seq 1 180); do grep -q WIP_END /root/wip-test.out && break; pgrep -f wip-test.sh >/dev/null || break; sleep 10; done
tail -n 30 /root/wip-test.out | cut -c1-220
