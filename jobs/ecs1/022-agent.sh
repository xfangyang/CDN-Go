journalctl -u cdn-s8-master-api --since "12 min ago" --no-pager -o cat | grep -i "agent" | grep -v "code=200" | tail -n 6 | sed 's/service.id=.*ts=[^ ]* //' | cut -c1-700
