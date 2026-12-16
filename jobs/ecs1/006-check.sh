tail -n 15 /root/s8.out
pgrep -af 'go |cdn-|turbo|e2e.test' | cut -c1-110 | head
systemctl is-active cdn-s8-license-api cdn-s8-master-api cdn-s8-master-task
