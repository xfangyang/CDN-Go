ps -eo pid,rss,args --sort=-rss | head -8 | cut -c1-110
pkill -f 'turbo|vite|esbuild|pnpm' 2>/dev/null; true
if [ ! -f /swapfile2 ]; then fallocate -l 8G /swapfile2 && chmod 600 /swapfile2 && mkswap /swapfile2 >/dev/null && swapon /swapfile2; fi
sync; echo 1 > /proc/sys/vm/drop_caches
free -m | sed -n 2,3p
