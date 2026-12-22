# CC publish fix: integration tests for an uncommitted change, on a throwaway empty database
export HOME=/root
cat > /root/wip-test.sh <<'REL'
set -u
export HOME=/root
. /etc/profile.d/cdn-go.sh
d=$(mktemp -d /tmp/cdn-wip.XXXXXX)
git clone -q /opt/cdn-go-src "$d/src" && cd "$d/src" && git log --oneline -1
base64 -d <<'P' | gunzip | git apply
H4sIAAAAAAACA7VYW2/aSBR+hl8xm4eVHYyBcAnpKlIjSCu026bNRbvaqoqMPYBV46Ez45Kqyn/fc86MwQYacuk+RMbjmXP5zncu
kyieTFi9Po01CxrjIPzC06gRLBaNIJrHaUNx+S0OeSNONZdpkDSiQAeNMLyVfCH8qWDjZxyqxmnE71hz0mmOT9p93w/HYa8zbk9Y
q9nsdTrVer3+LGuqtVrteRa9fs3q7aNjr8dq+DhhsDDJ0pA5kh0OwkvY5rKbBRzj7wIdzrh0Qn3HQgEC77Q/ME+PiWXK5VUoFpxl
oKx95DHJv7LDxdi/qbJKJZ4wLiX77ZSlccJ+4FJFcp3JFNfx9b5aW207ZdJfZOMkVrPLLOE34IZCvR7DvzCUsOhbe0bD84+OFEt/
NHTdP8paamUtNdQCqkSmQUUYWgnD6wsU4JHlvY6TKR65Lm60Z0EYvN27hFa33fJaTVbrtjteq/MAXm/iRD8HrsUevMIQxCgtAzjo
wCbXoFevVNBwj869OgWkfLAHgfqYcfndcf2/wVfuWPQuZP7L2Nkq4rjC2Hw7KmHsghsZqAbHXIQUtCpU+GLBVth+F1BjyYpfTDCS
/zQqGX+exqR+n/Kuf9J5MO/QwLdSZIunUulFsJDGDVxsoJ6GDAlaAYPBV5+MoM+IdDDl+etPgTppdhGok1bX63RXSFnRVzFAxCdq
NzqwdshT7V+D+XFk4+IyB55EMyFdQsWqBcahvA2+KVwCXtNzYNQSc+MIGG1Xr5YxVJPSt3KqMIClWms02CbxIF52CRJJzzhJVExA
TL6BGYQZm6JgNhNJFKdTFphFPQs0sZXk4lEewdmIzU1lY0KyCTHTZw12Wb8aXZ/Xm30Pfg4G9Wa3Wtvi3K6seBhWyv+FBM1hQEjg
WdeAS/SgmD8yqc+SJC8sm9StbdAMiUuoUPWZB1+48+mzCbDHmh5LeOqQaqosEzDm1vAPt8sgnXLDRiPaSjpl0Dyhhzrm3RzwVykI
7LearSkP5ouR4fs+HIIzxeCvt0P0QyEjBTEFmCfxNJOBjgXU+RnZiIYbHiAt2HImFGcRnwRZojG+inhHsgtEiYE/KUcO5Y4owYKU
+AEagzDnWioi+2sZfAcbSAntigRXPsl9GnXKSDzMHYs6QJRn5po2EH8ModnistNT1iyxAEuEiUWGyooE+1kOD3nCIT3O9Ei9jxMn
T96t1B7lajF2uzO8tAUSHQ27kBE0fPTtTIVG5JuYJxE2t6cyOxVL4qlPAQI33oulUySy/U4cIQCMoMWXaREJjMMHGAuhzPpvuTbc
xHpb+GBIvcuqrbpebhVUp3zDX4R8QPxd859sMcXdYweDwe3Nh+HZ9fnwwAPaLR/TR0q5RgHHPGLASRPKVWJCRuA7ZlEUq2Cc4BiR
pWacSEVaH2dQB+txaihnyqEh8nbf3ZD96L5baDA5jdm6UOSBhMktVUGIOW6gQv37UmUtMXrBxeUWV6emvtwCWvpZN5ldUuzVJjru
d7vtLvf98VHvODjq9l90tdmp6Vl3nZ2ScLbotHo4W+Cj3V/NFtew491xs/tBKD2VXBG7B45mh3gWOrB/nc8NX7NYcsjOc4yPY6YK
t/Dl/GsWJLgONnJ/hLSksS6CioIpaepJ5OCcCFxvFIrtKyrEpt8Tbb3txs6A0sDyHTUdqtUMh7BCTccqZdoK9UwiHtV6+uXmAxFg
ZfJxzKHaUL+c+KE/oJMXmR6Lu1V1pQHnHwe+2+vALkRAheO6hTr3OHGszowFtg6gHHtnW5k/p0vTIL/LuSVXSrV1+0MF6qiZBvA2
XL7lkgWAd7fZG2RKizmXHvud7me4baXwEtwFSvwYRa/YnMI7BNrB73u3VNHK9WyDGi3PdnvlFHx0bLBdaEEHeeBNuA/cPWK2nd3h
q72h7nXV7Ct6quJpCgxeu2sW7osxpqih6SWi/hrL17V5r/GrraVI5blogwWvu23PB631aEUO5EOVbbRk2V+x0itlKjesaazBjwVb
VG7MfRGOzSJSq5jhDgZ6UGLHjZHmc/VJJVDq4AWr7htErPjVtpSpTY2VVpeNhYBWy6yXU4AA5yrqjXEKbZrdu5//l/g0HxGU3Nki
rezS7uAEmRZ2y2aA1CKQvByfAZTIPfm9+pfQKF1k2jkgKQfuwzHKv/zLpcDlXZlMgiiPU6FnWNHp1hRrNBaaBRggC//4wPJIMyyO
bNbSkMxHcNxH9Z33QuOMCx+McCDCn/z7IF6APThduNX/AIS8kZYDFQAA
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
