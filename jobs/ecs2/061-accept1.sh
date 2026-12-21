# CDN 验收第 1 轮（只读请求，访问测试站点 awm.pulsescdn.com，在节点本机发起）。
H=awm.pulsescdn.com
R="--resolve $H:443:127.0.0.1"
sleep 45
echo "bundle: $(readlink /opt/cdn-go/edge/current | sed 's#.*/bundles/##')"
t() { # name path [curl args]
  n=$1; p=$2; shift 2
  out=$(curl -sk -m 10 $R "$@" -D /tmp/h.$$ -o /tmp/b.$$ -w "code=%{http_code} http=%{http_version} t=%{time_total}" "https://$H$p" 2>&1)
  title=$(grep -o -i '<title>[^<]*' /tmp/b.$$ | head -1 | sed 's/<title>//')
  xc=$(grep -i '^x-cache' /tmp/h.$$ | tr -d '\r' | head -1)
  echo "[$n] $p -> $out title='$title' $xc"
}
echo "=== A 基础"
t "A1 https/h2 index" /index.html
t "A2 again (cache?)" /index.html
t "A3 again" /index.html
t "A4 http1.1" /index.html --http1.1
t "A5 tls1.2" /index.html --tlsv1.2 --tls-max 1.2
t "A6 tls1.3" /index.html --tlsv1.3
t "A7 plain path (origin 404 ok)" /plain/x
echo "--- headers of A3"; curl -sk -m 10 $R -D - -o /dev/null https://$H/index.html | tr -d '\r' | cut -c1-120 | head -14
echo "--- http->https"; curl -s -m 8 -D - -o /dev/null -H "Host: $H" http://127.0.0.1/index.html | tr -d '\r' | head -4
echo "=== B CC 挑战类型（预期都不是源站内容）"
for p in /t/js /t/shield5 /t/click-simple /t/slide-simple /t/captcha /t/rotate /t/click /t/slide /t/block /; do t "B" $p; done
echo "=== done"
