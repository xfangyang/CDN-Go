export HOME=/root
cat > /root/deploy-fe.sh <<'REL'
set -eu
export HOME=/root GOGC=50
. /etc/profile.d/cdn-go.sh
cd /opt/cdn-go-src
git pull -q; git log --oneline -1
sh scripts/s8/rebuild-master.sh
systemctl is-active cdn-s8-master-api cdn-s8-master-task
df -h / | tail -1
echo DEPLOYFE_DONE
REL
nohup sh /root/deploy-fe.sh > /root/deploy-fe.out 2>&1 &
sleep 5; cat /root/deploy-fe.out
