#!/bin/sh
# rehearsal step: stop the new master for 3 minutes, then start it again (restart is guaranteed by the trap)
units='cdn-s8-master-api cdn-s8-master-task'
trap 'systemctl start $units' EXIT INT TERM
echo "stop at $(date +%T)"
systemctl stop $units
for u in $units; do printf '%s=%s ' "$u" "$(systemctl is-active $u)"; done; echo
sleep 180
systemctl start $units
sleep 20
echo "started at $(date +%T)"
for u in $units; do printf '%s=%s ' "$u" "$(systemctl is-active $u)"; done; echo
echo OUTAGE_DONE
