export HOME=/root
. /etc/profile.d/cdn-go.sh
cd /opt/cdn-go-src && git pull -q && git log --oneline -1
nohup sh scripts/s8/prepare-es.sh 172.31.192.1 > /root/s8-es.out 2>&1 &
sleep 30; cat /root/s8-es.out
