tail -n 15 /root/s8.out
systemctl is-active cdn-s8-license-api cdn-s8-master-api cdn-s8-master-task
pgrep -af 'go -C|e2e.test' | cut -c1-90 | head -3
