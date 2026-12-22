# CC publish fix: integration tests for an uncommitted change, on a throwaway empty database
export HOME=/root
cat > /root/wip-test.sh <<'REL'
set -u
export HOME=/root
. /etc/profile.d/cdn-go.sh
d=$(mktemp -d /tmp/cdn-wip.XXXXXX)
git clone -q /opt/cdn-go-src "$d/src" && cd "$d/src" && git log --oneline -1
base64 -d <<'P' | gunzip | git apply
H4sIAAAAAAACA71XbXPaRhD+DL9irQ8ZCYSAxMaYjmdKDHGZEnCwaDrT6XgOdMBNhASnUyB18t+7e3qxsJ23OukHS+judm93n91n
155YLKBWWwoFrD5j83c88Opss6kzby2CesTlezHndREoLgPm1z2mWD0IPX4Tb5aS4VvyTegsQ5g9SbwsAo/v4QV/wU5bbO44bX58
yvnJHJqNRuv4uFyr1Z5oYblarT7Vyl9/hdpJ+8RuNqBK7xbgyiIO5mBKqIxQZJpITFDAAnpKZc7VHuYhat8r5yJ520D6Bz2I8dbW
sQ1bqLAlD5Qz3ZShVPpED8mjTRhEHM7hWbaptV8rpuJokm7fdudKhEEHjLfdgWto0SDcQeccpEM2RfjcmVa5ViqJBSgHxaXiXlfB
+TkEwodnzyD11GVyyZXLJQaG+aY+i1dZcEvSuUVOciUaZlx0Rxf9oZFuq1gGpJI+tSH3LjxKLrylrTtt/T2fx6Swx5nni4A8VmLN
I8XWm83MGfGdWdDidD3P1AFJrXZ+48xXKxdFwlhZVhJBDdZZyz5FrM6e2+2fhRX5qC3eZ/gkUcQvzCQ+DripLOeaqySWpjEZD4f9
3s3L7sXvht6YhL5PefkHlxFGwdw66a9kV1tGjpsIq6WjRXZav+C1BwHNAOD665PGBI2T4S7FkQDHCM3CfbowmY5Gg9ElZQCdmvD3
ItLAnsPWGXIW8XzptlxFdfU6dP0ohN2KB6BWHBSL3sGORbBiWMIeqQe2ZCKANWfBbiV8bkOMWxJYEKKEBJ/0OlodWnc0E/84LmrJ
sy5SUgRL885sy8ocTEO9EIGIViREBzhFwwb6QxmCCx/Gq+4Ao2zgr+nV5aTb698cxP1h8A6jlyZQq9HGKq+2Glj0Py+DHqur8eur
Yd/tG+mBvLJ0bld1KL5etClkrgaKToGIIOJK+dxz4O0Kg/c+QwThxE2mFF9vFKxC34tsECpKIF4hxCoEpM5OptXnCwXhBhNBaL1p
BuApSgxyOckEG9gKCxtCBA9v+wA+XishDLgDdZjURuNev9Y41Wq/wDBpvmzJvSWnFD2opNTbL8eyWkqjR5q+MfGqpUMA7nSki9+S
jYkT9xLy2h1fXeGSRdoyuixU69FnqvXjx8NqPXpYrekRvTgNFGZ5yvW4cYQmOS/5IpTcrByesmhf6agUtTeIIB4uP6SIQq5SdNP6
6EsZStMY9rvX/Zvh+No1Uor2fsj4caOwUzxxBsl0pIPI85P5SZPNWziILPiMtxvtHzSI5Pc8cRrJ9RBJNU8a9hlU6dU8y0lKxsHr
F432BQuY/GAqqJAI5rfj2jCHCtHPhS/wZYMnBdFAkv8WVNYo90rsEUeuQZV8GwuJjZqA7EYmiiwcJebvsLNhhmN7rhTgfsWQ9D3d
hnPBbUzMZEMD777XJt/EyAmm5bzF3sDN1MmErZyXTM1Xo3g94/LSNZt42eF+Uhf9N6bxZtqfUilZSLpxoP40c/Y1LW3KjHkZcxwS
BxZfTpFf7WVgEretWUQMJmlCodZsdbDafJxclkCIYiCF7xNXRkiN1OmyOIzCpBYUhWGc1HY+Jgx6JhlJVTbwLJpysspCz5O2f9+p
jOzspC060km7UOEgYSW86K/m3zZa5xVhKZjDH4XrjjptuEesVsEtV8acjn+OUXNfL/khMtqi3OOMdK0EkrwzdHB0yBuTwqYF0Src
RZgLKTxsQXCox7oc/VTYy6gtRSrc/Fc0CvPbVX/UQxo2HsWkWkpM6tDQvhH3R/ZtjDlzm2T+wOuk7idfNiSXdQpBseGAYpOtQ9at
QtMGndn4L8C12524usukIySuNZ0zp2F80o5/X7poV6zHI8aL64WESbr1/5suWN26nZFfncQxFD2U3DiD78z9IkngzfqGFCwKT3Z/
+V8ARbS5RQ8AAA==
P
git diff --stat | tail -1
image=$(docker inspect -f '{{.Config.Image}}' cdn-s8-postgres)
docker run -d --rm --name cdn-wip-pg -e POSTGRES_HOST_AUTH_METHOD=trust -p 127.0.0.1:55439:5432 "$image" >/dev/null
for i in $(seq 1 30); do docker exec cdn-wip-pg pg_isready -q -h 127.0.0.1 && break; sleep 2; done
cd backend
CDN_TEST_POSTGRES_ADMIN_URL='postgres://postgres@127.0.0.1:55439/postgres?sslmode=disable' \
  timeout 1700 go test -tags=integration -p 1 -count=1 -run 'M308' ./app/admin/service/internal/data/ 2>&1 |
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
