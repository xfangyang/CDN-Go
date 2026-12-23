#!/bin/sh
# read-only: agent errors since the reinstall
journalctl -u cdn-agent --since "22:40" --no-pager | grep -iE "error|fail|reject|500" | sed -E 's/.*cdn-agent\[[0-9]+\]: //; s/[A-Za-z0-9_+=-]{32,}/<masked>/g' | cut -c1-220 | head -20
echo DONE
