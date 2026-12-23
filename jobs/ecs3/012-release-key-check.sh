#!/bin/sh
# read-only: which release files exist on the new master (names only, no key contents)
ls /opt/cdn-go-s8/node-artifacts /opt/cdn-go-s8/node-artifacts/*/ 2>/dev/null
ls /opt/cdn-go-s8 | grep -ci 'release.*signing\|release.*private' | sed 's/^/release private key files: /'
grep -c CDN_MASTER_MONITOR_ARTIFACT /opt/cdn-go-s8/cdn-s8-master-api.env | sed 's/^/monitor catalog setting: /'
echo KEY_CHECK_DONE
