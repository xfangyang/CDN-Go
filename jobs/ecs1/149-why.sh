systemctl is-active cdn-s8-master-api cdn-s8-master-task
systemctl show cdn-s8-master-api -p ActiveState -p SubState -p NRestarts -p ExecMainStatus | tr '\n' ' '; echo
journalctl -u cdn-s8-master-api --no-pager -n 14 | cut -c1-260
ss -ltnp | grep -E ':(443|80|18443) ' | sed 's/users:/ /' | cut -c1-100
echo done
