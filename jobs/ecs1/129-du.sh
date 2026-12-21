# 只读：磁盘占用排查（不删除任何东西）。
df -h / | tail -1
du -xh --max-depth=1 / 2>/dev/null | sort -rh | head -12
echo "--- /root /opt /var"
du -xh --max-depth=1 /root 2>/dev/null | sort -rh | head -10
du -xh --max-depth=1 /opt 2>/dev/null | sort -rh | head -10
du -xh --max-depth=1 /var 2>/dev/null | sort -rh | head -8
du -xh --max-depth=2 /var/lib 2>/dev/null | sort -rh | head -8
echo "--- src"
du -xh --max-depth=1 /opt/cdn-go-src 2>/dev/null | sort -rh | head -8
du -xh --max-depth=1 /opt/cdn-go-s8 2>/dev/null | sort -rh | head -10
journalctl --disk-usage 2>/dev/null
echo "--- done"
