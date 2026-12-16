export HOME=/root
. /etc/profile.d/cdn-go.sh
cd /opt/cdn-go-src && git pull -q && git log --oneline -1
nohup sh -c 'sh scripts/s8/rebuild-master.sh && docker exec cdn-s8-postgres psql -U cdn -d cdn_master -c "update cdn_outbox set next_attempt_at=now() where id=1526 and status='"'"'RETRY'"'"'"' > /root/rebuild.out 2>&1 &
sleep 3; cat /root/rebuild.out
