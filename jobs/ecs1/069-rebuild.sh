export HOME=/root
. /etc/profile.d/cdn-go.sh
cd /opt/cdn-go-src && git pull -q && git log --oneline -1
nohup sh scripts/s8/rebuild-master.sh > /root/rebuild.out 2>&1 &
sleep 3; cat /root/rebuild.out
