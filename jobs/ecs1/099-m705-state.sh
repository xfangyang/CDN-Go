sleep 90; tail -4 /root/m705.out | cut -c1-300; systemctl is-active cdn-s8-master-api cdn-s8-master-task; journalctl -u cdn-s8-master-api --no-pager -n 8 2>/dev/null | cut -c1-250
