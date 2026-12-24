#!/bin/sh
# read-only: recent mail errors of the test master (addresses and long strings masked)
journalctl -u cdn-s8-master-task -u cdn-s8-master-api --since "-40 min" --no-pager | grep -iE "smtp|mail" | tail -8 | sed -E 's/^.{0,60}\]: //; s/[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+/<mail>/g; s/[A-Za-z0-9_+=\/-]{40,}/<masked>/g' | cut -c1-260
echo DONE
