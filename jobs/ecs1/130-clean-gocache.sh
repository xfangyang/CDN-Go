# 只清理可再生的 Go 构建缓存和 apt 缓存，不动 containerd/docker/数据库/ES。
export HOME=/root
. /etc/profile.d/cdn-go.sh
echo "before:"; df -h / | tail -1
du -xh --max-depth=1 /root/.cache 2>/dev/null | sort -rh | head -6
go clean -cache
apt-get clean
echo "after:"; df -h / | tail -1
du -xh --max-depth=1 /root/.cache 2>/dev/null | sort -rh | head -6
echo "--- done"
