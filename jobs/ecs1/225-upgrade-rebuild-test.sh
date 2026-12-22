# CC publish fix: integration tests for an uncommitted change, on a throwaway empty database
export HOME=/root
cat > /root/wip-test.sh <<'REL'
set -u
export HOME=/root
. /etc/profile.d/cdn-go.sh
d=$(mktemp -d /tmp/cdn-wip.XXXXXX)
git clone -q /opt/cdn-go-src "$d/src" && cd "$d/src" && git log --oneline -1
base64 -d <<'P' | gunzip | git apply
H4sIAAAAAAACA7VYbW/bOBL+nPwKnj8spNim7fglSRcB1nDS1Nhu0ibO7t0VRUBLtC1UlhSRqhMU+e83M6RsyXHe3N6HRBZFDocz
zzwzQz+YTFi9Pg00E42x8L7JyG+IJGkIfx5EDSXT74EnG0GkZRqJsOELLRqed5PKJObTmI23WLQbRL68Y81Jpzk+ah9y7o29Xmfc
nrBWs9nrdHbr9fpW2uxWq9XtNPrjD1Zv7x/UeqyKjyMGA5Ms8piTsr2BdwnTXHadwDL5l9DeTKaOp++YF4PAO80H5llj8SKS6ZUX
J5JlsFl7v8ZSecv2kjG/3mU7O8GEyTRl/zpmURCyHzi0k0qdpRGO4+vDbnU57ZilPMnGYaBml1kor+EYCvetMfzzvBQGudVneHL6
2UnjBR+euO7v5V2q5V2quAtsFWcatvA8K+FkdIECaqR5r+NkSvquixPtWhAGbw8uWavbbtVaTVbttju1VucZe70PQr2NuZIX7OV5
IEbpVMBCBya5xnr1nR1UvEbr3h2DpTjog4b6nMn03nH5P3BW6VjrXaT5L6Nnq2jHpY3Nt/2SjV04RgZbw8FcNCnsqnDDnxZshb18
BNyxpMUvBhjJfxuUzHnehqTDQ4q7w6POs3GHCp6lcZa8FUo/ZRbacc0u1lFvswwJWhoGna++GEFf0dJiKvPXJw111OyioY5a3Vqn
u7SUFX0VgInkRG22DoztyUjzEagf+NYvLnPgSTCLU5esYrcFxKG8NbwpHAJc03NgtiXkBj4g2o5eLQJgk9K3cqgwMMtutdFg68AD
f9khCCQ9kyRRsRh88h3UIJuxKQpmszj0g2jKhBnUM6EJrSQXl0of1vpsbpiNxSmbEDI5a7DL+tVwdFpvHtbg52BQb3Z3q48wtykq
njcrxX+Sws6eIEvgWtcYl+BBPn9lUPfDMCeWdehW12CGwCWrEPvMxTfpfPlqHFxjzRoLZeTQ1sQsE1DmxuAPp6cimkqDRiPaSjpm
kDwhhzrm3SzgyxAE9NudrSrPxouRwTmHRbCm6PzVdPC+F6e+Ap+CmSfBNEuFDmLg+RnpiIobHCAs2GIWK8l8ORFZqNG/inBHsgtA
CQA/kUQM5QdRMRMR4QN2FF6OtSj27a+FuAcdaBOa5cdScZL7NuiULfE8dqzVwUR5ZK5gA/5HF5opLjs+Zs0SCpAijC8y3KwIsKdi
+ESGEsKjr4fqPAidPHgfhfYw3xZ9tznCS1Mg0FGxi9SHhI9n6yvPiHwfyNDH5PZWZEfxgnDKyUFwjPN44RSBbL8TRsgARlDybVq0
BPrhE5SFQLP8TGqDTeTbwgcD6k1aPeL1cqognuIGv2jyAeF3hX/SxZB7jVUGg5vrTyf90elJpQawW7wmj5RijRyOccQAk8aVy8CE
iMB3jCI/UGIcYhmRRaaciOKoPs6AB+tBZCBn6NAA+XHeXZP96rxbSDA5jNmKKHJHQuUWKeFhjBtT4f4vhcpKov8TjcsNjk4Nv9yA
tfRWncwmKba18Q8Ou912V3Le8w66B0dHP9fabNxpq15noySsLTqtHtYW+Oi0lrXFCGb8ddDsfoqVnqZSEboHjmZ7uBYyMB/ldcNt
FqQSovMU/eOYqsItfDm9zUSI46Cj5EOEJZV1PjAKhqThE9/BOhGw3iiQ7TsiYpPvCba1x4mdAaQB5Rs4HdhqhkVYgdORpUxaoZxJ
wCOup19uXhCBrUw8jiWwDeXLCff4gFZeZHoc3y3ZlQqcfzvw3bYDmywCWziuW+C514ljdWY0sDyAcmzPtlR/Tk3TIO/l3NJRStz6
+MMO8KipBrAbLne5pAHYu9vsDTKl47lMa+w36s9w2nLDSzguQOLH0H/H5uTeE4Ad/H5wS4xW5rM1aLRqNtsrp3BGxzrbhRRUyR1v
3F1xXxDz+LAbzmo71BePauYVT6qCaQQIXh3XDDwUfUxeQ9VLQN1CcyW+U1O4pv2Kn188wHJqyVt5PFqHwevDMhFiubFKS/gNMh4p
wmylncrvgcI6bR7jaBwtM+T6+fNibVWekRGoqFvmajrYx0Dppa4qP1fTHAY/Fo6i8rM8FC26zkPVHVMfgoawCW3Jh1rO1RcVAlkq
PkTefk9EsPpoc9LUxtZyT5eN4xiMwuwRp2A/tBQl1yCCPM8e3K+/ApqPnNt8hUfzoxZxaYc2I1NkOrZT1r2jEpHKsncGwLEvEMTy
TmkYJZl2KiSl4j7vofzLf2Ua4/AmKiBBRARRrGeYEqjtCjQqC9kGFEgLNyfIr1QEY81nNfVIfTSO+6rEdR5rLJLhgxEOQPhT3g+C
BPTB8sTdrhTB5HSTJZCL4fn229RNy/PiQ3YOe22vxXlbtsVBT3jbFR8bt3hb1bFRBJYbvSMqN/BRvvM5hxXXZoEpQvF/qjfXhSge
Yi1vdm/ZHpTxUCeau8Ocwaj+NyJHIp1KbaPnIpKOdvmV1B+kCPXsvq8drMdx5EoLnSmn8uG0/3H04T8VGjSqYN9k5p3eSSpYsYIv
Xy0VQoxeiQ+X+qQSicLvT8BUfVTYlACrhsGcC0DePzs9H0G7cHbZPyn2C+VuoZxd7b3Tzo7my3PBpr/BUhp/MLdd6IWDVge9cNA6
qLX2/z9uwMseTBX9VAcTqPaBWkSksSsP7yl/jKHS8RmZASTPE2jX4Rd2d9i4Y3/wXTJNfvsdcifUgSKEp9IiDNkYEA8kgJcHc4GJ
NTKk4ZuG/QlDsynIXJWIUBlGcrF26wBJALMaZyO6TYJFykuDRJsrJjULElQi8CWJofMC/WvQ9BvMn0wkHJXOuJjJ6NGdRqDwfiUM
QFHqwM4vTqDQPbCXCc/g4/lrhDVHANEp2EzpFGxE2GE6mEs+gn+liymDnktqYE3zanYc3a0wWUHhlRU2jfAay++afpgPDwajtkF9
Gk85Hl6FqEjMpT2Gy5w9/CrsesVPoAMNY+GX7jFRKt1h/R3IhUz5uVxc3SvI6ebdbpTfmmuVZ16OiirugWsIwEXWWLunM98MMmkZ
XXcazV3sborfDZ8MI6fy+fr0mkK5cnl9fj48P6sUL0V+TSrZoqd9UoZNKt3eYXe/1drnfL/rdVvC6/2ipLJlP/u0HLopP4S0UoX/
rdU9uTNhe/N28/B9cAdwhwCYGXYsdbOly4s9kQQ5BowDbZUFkLlFl06RzZc5gkb/NryB4y3eavKmGf4YeyK0dIwZKc2Qq1/fVy5j
g/pjiFiV1CiXTHjKLTcX5uAxgIifKnA29uWVf/rDUQUDWyW8T/cyMGiMZOgrnRv2EiFSsyciqMGg/Y4CNTOtQByGWJIloYioeGwU
uO0dTbEe8w3xQmRg7abW2FFMgctrQJ+epPtaImpg6CINQ50a8U0VtrFpFQrtt9gUtb15lUWrT1j0F6qyvCy7Nfnzf2291zWkHwAA
P
git diff --stat | tail -1
image=$(docker inspect -f '{{.Config.Image}}' cdn-s8-postgres)
docker run -d --rm --name cdn-wip-pg -e POSTGRES_HOST_AUTH_METHOD=trust -p 127.0.0.1:55439:5432 "$image" >/dev/null
for i in $(seq 1 30); do docker exec cdn-wip-pg pg_isready -q -h 127.0.0.1 && break; sleep 2; done
cd backend
CDN_TEST_POSTGRES_ADMIN_URL='postgres://postgres@127.0.0.1:55439/postgres?sslmode=disable' \
  timeout 1700 go test -tags=integration -p 1 -count=1 -run 'M308|M705' ./app/admin/service/internal/data/ 2>&1 |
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
