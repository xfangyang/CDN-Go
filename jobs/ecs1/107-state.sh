sleep 110; tail -3 /root/rebuild.out | cut -c1-250; free -m | sed -n 2p; systemctl is-active cdn-s8-master-api; ls -la /opt/cdn-go-s8/bin/cdn-master
