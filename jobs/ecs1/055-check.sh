cat /root/rebuild.out; pgrep -af "rebuild-master" | head -1 | cut -c1-80
for N in 84a82q70l2qf.pulsehighspeedcdn.com 0wqt0dgqosq6.pulsehighspeedcdn.com; do echo "== $N"; dig +short +time=5 +tries=1 @vip7.alidns.com $N; done
journalctl -u cdn-s8-master-task --since "-6min" --no-pager 2>&1 | grep -i "dns provider failure" | tail -3 | sed 's/.*msg=/msg=/' | cut -c1-160
