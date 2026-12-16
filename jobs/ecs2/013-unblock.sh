# 临时绕过：Ubuntu 的 /var/log 是 775(root:syslog)，当前节点版本的安全检查拒绝它；修复版 Agent 发布前先去掉组写权限。
chmod g-w /var/log && stat -c '%a %U:%G %n' /var/log
