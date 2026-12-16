cat /root/rebuild.out; pgrep -af "go build|rebuild-master" | head -3 | cut -c1-120
systemctl is-active cdn-s8-master-api cdn-s8-master-task
