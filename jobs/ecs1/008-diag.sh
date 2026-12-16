uptime; free -m | sed -n 2,3p
ps -eo pid,etime,pcpu,rss,args --sort=-pcpu | head -6 | cut -c1-140
