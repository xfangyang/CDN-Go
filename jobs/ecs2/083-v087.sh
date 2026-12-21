/opt/cdn-go/agent/bin/cdn-agent --version; systemctl is-active cdn-agent cdn-edge; readlink /opt/cdn-go/edge/current
journalctl -u cdn-agent --since '-10 min' --no-pager | grep -i -E 'upgrade|CONFIG_|fail' | tail -n 5 | cut -c1-200
