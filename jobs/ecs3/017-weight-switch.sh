#!/bin/sh
# read-only: the logged weight switch structure (names, flags, counts only)
journalctl -u cdn-s8-master-task --since "2026-12-23 17:49" --no-pager 2>/dev/null | grep -iE "weight switch|dns provider failure" | tail -8 | sed -E 's/.*level=/level=/' | cut -c1-330
echo SWITCH_DONE
