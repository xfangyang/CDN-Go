#!/bin/sh
# read-only: why cdn-filebeat is not running yet (long token-like strings masked)
for u in cdn-agent cdn-edge cdn-filebeat; do printf '%s=%s ' "$u" "$(systemctl is-active $u)"; done; echo
systemctl show cdn-filebeat -p ActiveState -p SubState -p Result -p ExecMainStatus -p NRestarts -p ConditionResult | tr '\n' ' '; echo
journalctl -u cdn-filebeat --since "-20 min" --no-pager | tail -8 | sed -E 's/^.{0,60}\]: //; s/[A-Za-z0-9_+=-]{32,}/<masked>/g' | cut -c1-240
echo "--- agent"
journalctl -u cdn-agent --since "-12 min" --no-pager | grep -iE "filebeat|credential|error|fail" | tail -8 | sed -E 's/^.{0,60}\]: //; s/[A-Za-z0-9_+=-]{32,}/<masked>/g' | cut -c1-240
echo DONE
