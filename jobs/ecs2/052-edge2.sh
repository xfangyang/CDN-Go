# 只读：边缘进程深查（不改任何东西）。
uptime; free -m | sed -n 2p
echo "--- top"; ps -eo pid,user,pcpu,pmem,stat,etime,args --sort=-pcpu | head -8 | cut -c1-170
echo "--- cache dir perms"
stat -c '%a %U:%G %n' /var/cache/cdn-go /var/cache/cdn-go/cc /var/cache/cdn-go/cc/SLIDE 2>&1
ls /var/cache/cdn-go/cc/SLIDE | wc -l
ls -l /var/cache/cdn-go/cc/SLIDE | sed -n 2,4p | cut -c1-120
grep -n -E '^user|^worker' /opt/cdn-go/edge/conf/nginx.conf | head -3
ps -o user= -p $(pgrep -f 'nginx: worker' | head -1)
echo "--- error log (no unlink)"
grep -v 'unlink()' /var/log/cdn-go/error.log | tail -n 25 | cut -c1-260
echo "--- unlink count"; grep -c 'unlink()' /var/log/cdn-go/error.log
echo "--- listen backlog"; ss -ltn | grep -E ':443|:80 ' ; ss -tn state established '( sport = :443 )' | wc -l
echo "--- local https (verbose)"
curl -sS -m 10 -vk --resolve awm.pulsescdn.com:443:127.0.0.1 https://awm.pulsescdn.com/ -o /dev/null 2>&1 | head -12 | cut -c1-160
echo "--- done"
