/opt/cdn-go/agent/bin/cdn-agent --version; systemctl is-active cdn-agent cdn-edge; readlink /opt/cdn-go/edge/current
journalctl -u cdn-agent --since '-3 min' --no-pager | grep -v "connection refused" | tail -n 6 | cut -c1-200
