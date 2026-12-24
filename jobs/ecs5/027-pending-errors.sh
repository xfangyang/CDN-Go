#!/bin/sh
# read-only: what the agent reported while node 4 was waiting for initialization today
journalctl -u cdn-agent --since "2026-12-24 10:30" --until "2026-12-24 10:55" --no-pager | grep -iE "fail|error" | sed -E 's/^.*cdn-agent\[[0-9]+\]: //; s/^[0-9\/]+ /[t] /; s/[A-Za-z0-9+\/=]*[a-z][A-Za-z0-9+\/=]*[0-9][A-Za-z0-9+\/=]{30,}/<masked>/g' | cut -c1-200 | sort | uniq -c | head -8
echo DONE
