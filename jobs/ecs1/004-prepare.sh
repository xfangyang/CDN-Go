export HOME=/root
. /etc/profile.d/cdn-go.sh
cd /opt/cdn-go-src && git pull -q && git log --oneline -1
go version && pnpm --version
nohup sh scripts/s8/prepare-master.sh 47.237.111.116 172.31.192.1 > /root/s8.out 2>&1 &
sleep 20; cat /root/s8.out
