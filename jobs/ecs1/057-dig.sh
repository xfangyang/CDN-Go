for N in 84a82q70l2qf.pulsehighspeedcdn.com 0wqt0dgqosq6.pulsehighspeedcdn.com; do echo "== $N"; dig +short +time=5 +tries=1 @vip7.alidns.com $N; done
journalctl -u cdn-s8-master-task --since "-10min" --no-pager 2>&1 | grep -i "dns provider failure" | tail -3 | sed 's/.*msg=/msg=/;s/service.id.*//' | cut -c1-160
P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master"
$P -c "select id,status,attempts,next_attempt_at,left(last_error,80) from cdn_outbox where id=1526" 2>&1
date -u
