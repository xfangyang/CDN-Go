# read-only: which kernel sets exist, and recent unblock errors
set -u
echo "sets: $(ipset list -n 2>&1 | tr '\n' ' ')"
ipset del -exist cdn_ban 203.0.113.1 >/dev/null 2>&1; echo "del on cdn_ban exit=$?"
ls /var/log/cdn-go/ 2>/dev/null | tr '\n' ' '; echo
journalctl -u cdn-agent --since "-2 hours" --no-pager | grep -iE "unblock|ipset|firewall" | sed -E 's/[A-Za-z0-9_+=-]{32,}/<masked>/g' | cut -c1-200 | tail -5
echo CHECK_DONE
