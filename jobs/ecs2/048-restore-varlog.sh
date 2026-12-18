# 还原临时绕过：把 /var/log 恢复为 Ubuntu 默认的 775，用于验证 0.8.3（含 f81aa693）的安全检查。
echo "--- before"; stat -c '%a %U:%G %n' /var/log
echo "--- agent"; /opt/cdn-go/agent/bin/cdn-agent --version 2>&1 | head -1
chmod 775 /var/log
echo "--- after"; stat -c '%a %U:%G %n' /var/log
for s in cdn-agent cdn-edge cdn-filebeat; do printf '%s ' "$s"; systemctl is-active "$s"; done
