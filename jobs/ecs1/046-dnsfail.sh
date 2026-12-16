journalctl -u cdn-s8-master-api --since "-30min" --no-pager 2>&1 | grep -i "dns provider failure" | tail -5 | sed 's/.*dns provider failure/dns provider failure/' | cut -c1-300
