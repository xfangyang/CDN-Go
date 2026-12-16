tail -n 15 /root/s8.out
tail -n 3 /opt/cdn-go-s8/web-build.log 2>/dev/null | cut -c1-200
pgrep -af "turbo|vite|prepare-master" | cut -c1-100 | head -5
free -m | sed -n 2p
