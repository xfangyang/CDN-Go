# 只读：ECS-1 当前源码版本与已部署二进制时间。
export HOME=/root
cd /opt/cdn-go-src && git log --oneline -1 && git status -sb | head -3
ls -l --time-style=long-iso /opt/cdn-go-s8/bin/ | tail -n 6
ls /opt/cdn-go-s8/node-artifacts | head; ls /opt/cdn-go-s8/node-artifacts/* 2>/dev/null | head -20
systemctl cat cdn-s8-license-api 2>/dev/null | grep -E 'ExecStart|Environment' | sed 's/=.*KEY.*/=<hidden>/' | cut -c1-160
echo "--- done"
