curl -s -m 8 -v -o /dev/null -H "Host: awm.pulsescdn.com" http://127.0.0.1/ 2>&1 | head -12
ss -ltn | grep -E ":(80|443) "
