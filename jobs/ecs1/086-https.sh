cat /root/rebuild.out; pgrep -af rebuild-master | head -1 | cut -c1-60
N=awm.pulsescdn.com
echo "-- http"; curl -s -m 10 -o /dev/null -w "code=%{http_code} ver=%{http_version}\n" http://$N/
echo "-- https h1.1"; curl -s -m 10 --http1.1 -o /dev/null -w "code=%{http_code} ver=%{http_version} verify=%{ssl_verify_result}\n" https://$N/
echo "-- https h2"; curl -s -m 10 --http2 -D - -o /dev/null https://$N/ | grep -iE "^HTTP|x-cache|via|strict"
echo "-- h2 again"; curl -s -m 10 --http2 -o /dev/null -w "code=%{http_code} ver=%{http_version}\n" https://$N/
echo "-- cert"; echo | openssl s_client -connect $N:443 -servername $N -alpn h2 2>/dev/null | grep -E "issuer=|ALPN|Verify return" | head -4
