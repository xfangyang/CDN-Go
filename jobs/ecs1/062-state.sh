date -u; cat /root/rebuild.out; pgrep -af rebuild-master | head -1 | cut -c1-60
systemctl is-active cdn-s8-master-api cdn-s8-master-task
ss -ltn | grep -E ":(443|18443|80) " | head
journalctl -u cdn-s8-master-api --since "-4min" --no-pager | grep -iv "level=INFO" | tail -6 | cut -c1-260
