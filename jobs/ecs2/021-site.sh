for i in 1 2; do echo "-- request $i"; curl -s -m 8 -D - -o /dev/null -H "Host: awm.pulsescdn.com" http://127.0.0.1/ | head -15; sleep 1; done
echo "-- body"; curl -s -m 8 -H "Host: awm.pulsescdn.com" http://127.0.0.1/ | head -5
echo "-- https/h2"; curl -sk -m 8 --http2 -o /dev/null -w "code=%{http_code} ver=%{http_version}\n" --resolve awm.pulsescdn.com:443:127.0.0.1 https://awm.pulsescdn.com/
