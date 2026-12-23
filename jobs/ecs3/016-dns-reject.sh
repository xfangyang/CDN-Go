#!/bin/sh
# read-only: why was the last DNS write rejected
journalctl -u cdn-s8-master-task --since "2026-12-23 17:40" --no-pager 2>/dev/null | grep -iE "duplicate|UpdateDomainRecord|DNSSLB|rejected|provider" | tail -12 | cut -c1-400 | sed -E 's/[A-Za-z0-9_+=-]{32,}/<masked>/g'
journalctl -u cdn-s8-master-task --since "2026-12-23 17:40" --no-pager | wc -l
echo REJECT_DONE
