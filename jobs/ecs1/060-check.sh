cat /root/rebuild.out; pgrep -af rebuild-master | head -1 | cut -c1-60
for N in 84a82q70l2qf.pulsehighspeedcdn.com 0wqt0dgqosq6.pulsehighspeedcdn.com; do echo "== $N"; dig +short +time=5 +tries=1 @vip7.alidns.com $N; done
journalctl -u cdn-s8-master-task --since "-8min" --no-pager 2>&1 | grep -i "dns provider failure" | tail -3 | sed 's/.*msg=/msg=/;s/service.id.*//' | cut -c1-160
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -c "select id,status,attempts,next_attempt_at from cdn_outbox where id=1526" 2>&1
