journalctl -u cdn-s8-master-task --since "-25min" --no-pager 2>&1 | grep -i "aliyun weight switch\|dns provider failure" | tail -8 | sed 's/.*msg=//;s/ service.id.*//' | cut -c1-300
for N in 84a82q70l2qf.pulsehighspeedcdn.com 0wqt0dgqosq6.pulsehighspeedcdn.com; do echo "== $N"; dig +short +time=5 +tries=1 @vip7.alidns.com $N; done
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -c "select id,status,attempts,next_attempt_at from cdn_outbox where id=1526" 2>&1
