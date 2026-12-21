H=awm.pulsescdn.com; R="--resolve $H:443:127.0.0.1 --interface 127.0.0.3"
echo "--- cached HIT, range"; curl -sk -m 8 $R -r 0-4 -D - https://$H/index.html | tr -d '\r'
echo "--- plain HEAD"; curl -sk -m 8 $R -I https://$H/index.html | tr -d '\r'
echo "--- origin direct range"; curl -s -m 6 -r 0-4 -D - http://47.236.66.47:8082/index.html | tr -d '\r'
echo "--- conf grep"; B=/opt/cdn-go/agent/bundles/17/runtime/conf; grep -rn -i 'range\|gzip\|proxy_buffering\|proxy_request_buffering\|proxy_http_version' $B | cut -c1-170 | head -20
echo done
