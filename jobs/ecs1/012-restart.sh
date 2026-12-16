export HOME=/root
. /etc/profile.d/cdn-go.sh
pkill -f prepare-master.sh; pkill -f 'go test -count=1'; pkill -f e2e.test; pkill -f 'go -C /opt/cdn-go-src'; pkill -f 'tool/linux_amd64/compile'; pkill -f 'tool/linux_amd64/link'
sleep 5
free -m | sed -n 2,3p
cd /opt/cdn-go-src && git pull -q && git log --oneline -1
nohup sh scripts/s8/prepare-master.sh 47.237.111.116 172.31.192.1 > /root/s8.out 2>&1 &
sleep 5; cat /root/s8.out
