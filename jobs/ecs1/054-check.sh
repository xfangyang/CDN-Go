cat /root/rebuild.out; pgrep -af "rebuild-master|go build|compile" | head -3 | cut -c1-120; ls -l --time-style=full-iso /opt/cdn-go-s8/bin/cdn-master | cut -c1-120; date
