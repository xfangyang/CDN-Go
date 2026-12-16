ls /opt/cdn-go/edge/runtime/lualib/cdn 2>&1 | tr '\n' ' '; echo
ls /opt/cdn-go/agent/bundles/6/runtime/lua/cdn 2>&1 | tr '\n' ' '; echo
ls -ld /opt/cdn-go/edge/runtime/lualib/cdn /opt/cdn-go/edge/runtime /opt/cdn-go/edge/runtime/lualib 2>&1
curl -s -m 8 -o /dev/null -H "Host: awm.pulsescdn.com" http://127.0.0.1/.well-known/acme-challenge/probe
grep -n "lua entry thread aborted\|runtime error\|module 'cdn.acme'\|attempt to" /var/log/cdn-go/error.log | tail -3 | cut -c1-300
