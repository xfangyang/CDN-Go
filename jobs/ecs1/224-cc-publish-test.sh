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
AAA=
P
git diff --stat | tail -1
image=$(docker inspect -f '{{.Config.Image}}' cdn-s8-postgres)
docker run -d --rm --name cdn-wip-pg -e POSTGRES_HOST_AUTH_METHOD=trust -p 127.0.0.1:55439:5432 "$image" >/dev/null
for i in $(seq 1 30); do docker exec cdn-wip-pg pg_isready -q -h 127.0.0.1 && break; sleep 2; done
cd backend
CDN_TEST_POSTGRES_ADMIN_URL='postgres://postgres@127.0.0.1:55439/postgres?sslmode=disable' \
  timeout 1700 go test -tags=integration -p 1 -count=1 -run 'M701|M703|M705|RCC0' ./app/admin/service/internal/data/ 2>&1 |
  grep -vE '^(time=|level=|DEBUG|INFO|WARN|20[0-9]{2}[-/])' | grep -E '^(FAIL|ok|panic)|--- (FAIL|PASS|SKIP)|_test.go:[0-9]+|Error Trace|Error:|expected|actual|Messages|^\\s+[A-Z_]{6,}|error:' | grep -v PASS | head -30
docker rm -f cdn-wip-pg >/dev/null
rm -rf "$d"
echo WIP_END
REL
: > /root/wip-test.out
nohup sh /root/wip-test.sh > /root/wip-test.out 2>&1 &
sleep 2
for i in $(seq 1 180); do grep -q WIP_END /root/wip-test.out && break; pgrep -f wip-test.sh >/dev/null || break; sleep 10; done
tail -n 30 /root/wip-test.out | cut -c1-220
