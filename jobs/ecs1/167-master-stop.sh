trap 'systemctl start cdn-s8-master-api cdn-s8-master-task' EXIT
systemctl stop cdn-s8-master-api cdn-s8-master-task
echo "stopped at $(date -u +%T)"
sleep 130
