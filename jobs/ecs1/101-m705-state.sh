sleep 105; tail -3 /root/m705.out | cut -c1-300; ls -la /opt/cdn-go-s8/bin/cdn-master; pgrep -fa 'go|compile|link' | head -3 | cut -c1-120
