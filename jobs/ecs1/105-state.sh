sleep 100; cat /root/rebuild.out | tail -5 | cut -c1-250; tail -3 /opt/cdn-go-s8/web-build.log 2>/dev/null | cut -c1-200; free -m | sed -n 2p
