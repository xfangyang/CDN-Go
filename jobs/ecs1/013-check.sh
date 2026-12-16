tail -n 15 /root/s8.out
systemctl is-active cdn-s8-license-api cdn-s8-master-api cdn-s8-master-task
ps -eo pid,etime,pcpu,rss,args --sort=-pcpu | head -4 | cut -c1-120
free -m | sed -n 2,3p; vmstat 1 2 | tail -1
