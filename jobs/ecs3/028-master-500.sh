#!/bin/sh
# read-only: master errors around the reinstall
journalctl -u cdn-s8-master-api --since "22:45" --until "22:56" --no-pager | grep -E "code=5[0-9][0-9]|ERROR|level=error|\" 500|panic" | sed -E 's/.*cdn-master\[[0-9]+\]: //; s/[A-Za-z0-9_+=-]{32,}/<masked>/g; s/args=.*(code=)/args=<omitted> \1/' | cut -c1-320 | head -16
echo DONE
