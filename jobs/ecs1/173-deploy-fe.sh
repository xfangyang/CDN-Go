export HOME=/root
cat > /root/deploy-fe2.sh <<'REL'
set -eu
export HOME=/root GOGC=50
. /etc/profile.d/cdn-go.sh
cd /opt/cdn-go-src
git pull -q; git log --oneline -1
sh scripts/s8/rebuild-master.sh
systemctl is-active cdn-s8-master-api cdn-s8-master-task
echo DEPLOYFE_DONE
REL
: > /root/deploy-fe2.out
nohup sh /root/deploy-fe2.sh > /root/deploy-fe2.out 2>&1 &
sleep 2
for i in $(seq 1 120); do grep -q DEPLOYFE_DONE /root/deploy-fe2.out && break; pgrep -f deploy-fe2.sh >/dev/null || break; sleep 10; done
tail -n 6 /root/deploy-fe2.out | cut -c1-200
