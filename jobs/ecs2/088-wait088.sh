for i in $(seq 1 36); do v=$(/opt/cdn-go/agent/bin/cdn-agent --version 2>&1 | tail -1); case "$v" in *0.8.8*) break;; esac; sleep 10; done
echo "version=$v"; systemctl is-active cdn-agent cdn-edge; readlink /opt/cdn-go/edge/current
