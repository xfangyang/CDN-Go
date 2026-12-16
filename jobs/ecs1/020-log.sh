journalctl -u cdn-s8-master-api --since "15 min ago" --no-pager | grep -iv "password\|credential\|token\|secret" | tail -n 25 | cut -c1-260
