# why the agent did not take the upgrade: its own log lines, long tokens masked, and upgrade state file names
mask() { sed -E 's/[A-Za-z0-9+\/_=-]{24,}/***/g' | cut -c1-200; }
echo "service: $(systemctl is-active cdn-agent) since $(systemctl show -p ActiveEnterTimestamp --value cdn-agent) restarts $(systemctl show -p NRestarts --value cdn-agent)"
echo "--- upgrade related"
journalctl -u cdn-agent --since "13:19" --no-pager -o short 2>/dev/null | grep -iE "upgrade|rollback|task|claim|health" | sed -E 's/^[A-Z][a-z]{2} [0-9]+ //; s/ [^ ]+ cdn-agent\[[0-9]+\]:/ /' | mask | uniq -f1 -c | tail -14
echo "--- errors"
journalctl -u cdn-agent --since "13:30" --no-pager -o cat 2>/dev/null | grep -iE "error|fail|refus|denied" | mask | sed -E 's/[0-9]{4}-[0-9T:.+Z-]+//g' | sort | uniq -c | sort -rn | head -6
echo "--- state files"
ls -la --time-style=+%H:%M /opt/cdn-go/agent /var/lib/cdn-go* 2>/dev/null | awk '{print $6, $7}' | grep -iE "upgrade|rollback|journal|previous|state|pending" | head -10
