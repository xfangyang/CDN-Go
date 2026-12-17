readlink /opt/cdn-go/edge/current
grep -c "proxy_temp_path" /opt/cdn-go/agent/bundles/10/runtime/conf/nginx.conf; grep -n "cdn_acme_dir {" /opt/cdn-go/agent/bundles/10/runtime/conf/nginx.conf | cut -c1-160
# Revert my manual permission workaround to the installer's private modes.
chmod 0700 /opt/cdn-go /opt/cdn-go/edge /opt/cdn-go/edge/runtime /opt/cdn-go/edge/runtime/lualib
find /opt/cdn-go/edge/runtime/lualib -type d -exec chmod 0700 {} +
find /opt/cdn-go/edge/runtime/lualib -type f -perm /111 -exec chmod 0700 {} +
find /opt/cdn-go/edge/runtime/lualib -type f ! -perm /111 -exec chmod 0600 {} +
ls -ld /opt/cdn-go /opt/cdn-go/edge /opt/cdn-go/edge/runtime /opt/cdn-go/edge/runtime/lualib | cut -c1-60
: > /var/log/cdn-go/error.log.mark; M=$(wc -l < /var/log/cdn-go/error.log)
systemctl restart cdn-edge; sleep 6; systemctl is-active cdn-edge
for i in 1 2; do curl -s -m 8 -D - -o /dev/null -H "Host: awm.pulsescdn.com" "http://127.0.0.1/b.html?v=$$" | grep -iE "^HTTP|x-cache"; done
curl -sk -m 8 --http2 -o /dev/null -w "https code=%{http_code} ver=%{http_version}\n" --resolve awm.pulsescdn.com:443:127.0.0.1 https://awm.pulsescdn.com/
CD=$(grep -o "cdn_acme_dir { default '[^']*'" /opt/cdn-go/agent/bundles/10/runtime/conf/nginx.conf | sed "s/.*'\(.*\)'/\1/"); echo "acme dir: $CD"; ls -ld $CD
T=probeprobeprobe0123456789; mkdir -p $CD; printf "$T.thumbprintthumbprintthumbprint0123456789" > $CD/$T; chmod 0644 $CD/$T
curl -s -m 8 -i -H "Host: awm.pulsescdn.com" http://127.0.0.1/.well-known/acme-challenge/$T | sed -n '1p;$p'
rm -f $CD/$T
echo "-- new errors since restart"; tail -n +$((M+1)) /var/log/cdn-go/error.log | grep -E "crit|error" | tail -5 | cut -c1-250
