journalctl -u cdn-s8-master-api --since '-15 min' --no-pager | grep -v 'level=INFO' | sed -E 's/service\.id=.*caller=[^ ]* //' | cut -c1-400 | tail -n 14
echo "--- line-groups via local"
echo done
