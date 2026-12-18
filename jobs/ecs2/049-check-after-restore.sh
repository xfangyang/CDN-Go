# 只读：恢复 /var/log 权限后，看 Agent 最近的告警（不含密钥）。
stat -c '%a %U:%G %n' /var/log
journalctl -u cdn-agent --since '-10 min' --no-pager 2>/dev/null | grep -iE 'unsafe|permission|writable|ancestor|RENDER|FAILED|failed' | grep -v FIREWALL_CONTROL_HTTP_404 | tail -n 10 | cut -c1-260
echo "--- done"
