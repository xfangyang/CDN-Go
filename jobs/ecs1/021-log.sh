journalctl -u cdn-s8-master-api --since "10 min ago" --no-pager -o cat | grep "level=ERROR\|level=INFO" | tail -n 6 | sed 's/service.id=.*ts=[^ ]* //' | cut -c1-600
