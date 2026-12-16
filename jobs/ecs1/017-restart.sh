export HOME=/root
. /etc/profile.d/cdn-go.sh
nproc; free -m | sed -n 2,3p
docker ps --format '{{.Names}} {{.Status}}'
pgrep -f prepare-master.sh >/dev/null && { echo "already running"; exit 0; }
cd /opt/cdn-go-src && git pull -q && git log --oneline -1
nohup sh scripts/s8/prepare-master.sh 47.237.111.116 172.31.192.1 > /root/s8.out 2>&1 &
sleep 5; cat /root/s8.out
