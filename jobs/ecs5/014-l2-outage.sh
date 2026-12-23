#!/bin/sh
# owner approved L2 test: stop the edge service on the second-layer node for 90s, then start it
trap 'systemctl start cdn-edge' EXIT
sleep 20
echo "stop $(date +%T)"; systemctl stop cdn-edge
sleep 90
systemctl start cdn-edge; echo "start $(date +%T) edge=$(systemctl is-active cdn-edge)"
