tail -n 8 /root/deploy084.out | cut -c1-300
echo "--- mem"; free -m | sed -n 2p; df -h / | tail -1; uptime
