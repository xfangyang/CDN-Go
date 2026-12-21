readlink /opt/cdn-go/edge/current; ls -la --time-style=full-iso /opt/cdn-go/agent/bundles | tail -4
grep -rho 'tls_handshake_limit[^,}]*' /opt/cdn-go/agent/bundles/2*/runtime/ 2>/dev/null | sort | uniq -c | head
journalctl -u cdn-agent --since '-20 min' --no-pager | grep -i -E 'bundle|publish|apply|render' | tail -n 8 | cut -c1-220
