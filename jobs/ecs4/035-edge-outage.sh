#!/bin/sh
# approved test: stop the web service on this node for 150 s, then start it (restart guaranteed by the trap)
trap 'systemctl start cdn-edge.service' EXIT INT TERM
sleep 20
echo "stop at $(date +%T)"
systemctl stop cdn-edge.service
echo "edge=$(systemctl is-active cdn-edge.service)"
sleep 150
echo "edge before start=$(systemctl is-active cdn-edge.service)"
systemctl start cdn-edge.service
sleep 5
echo "started at $(date +%T) edge=$(systemctl is-active cdn-edge.service)"
echo EDGE_OUTAGE_DONE
