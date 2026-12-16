sleep 20
for i in 1 2 3; do echo "-- request $i"; curl -s -m 8 -D - -o /dev/null -H "Host: awm.pulsescdn.com" http://127.0.0.1/ | grep -i "HTTP/\|x-cache\|^age\|via"; sleep 1; done
