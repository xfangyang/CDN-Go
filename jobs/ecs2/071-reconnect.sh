journalctl -u cdn-agent --since '-4 min' --no-pager | grep -c 'Agent operation failed'
journalctl -u cdn-agent --since '-1 min' --no-pager | grep -v FIREWALL_CONTROL | tail -n 3 | cut -c1-160
