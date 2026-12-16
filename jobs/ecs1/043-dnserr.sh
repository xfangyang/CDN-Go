#!/bin/sh
journalctl -u cdn-s8-master-api --since "-10min" --no-pager 2>&1 | grep "PackagePlanService/Create" | grep "level=ERROR" | tail -1 | sed 's/.*code=/code=/' | cut -c1-1800
