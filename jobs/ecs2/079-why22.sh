date; readlink /opt/cdn-go/edge/current; ls -la /opt/cdn-go/agent/bundles/22 /opt/cdn-go/agent/bundles/22/runtime 2>&1 | head -12
journalctl -u cdn-agent --since '-30 min' --no-pager | tail -n 40 | cut -c1-260
echo ---; /opt/cdn-go/edge/bin/openresty -t -p /opt/cdn-go/agent/bundles/22/runtime -c /opt/cdn-go/agent/bundles/22/runtime/conf/nginx.conf 2>&1 | tail -5 | cut -c1-260
