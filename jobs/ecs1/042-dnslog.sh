#!/bin/sh
journalctl -u cdn-s8-master-api --since "-25min" --no-pager 2>&1 | grep -i "dns\|package\|PROVIDER\|aliyun" | tail -25 | cut -c1-500
