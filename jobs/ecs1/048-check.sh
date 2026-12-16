cat /root/rebuild.out; pgrep -af "rebuild-master" | head -2 | cut -c1-100
systemctl is-active cdn-s8-master-api cdn-s8-master-task
