# WAF subscription library on test site t2: the test path must be blocked, others must not
sleep 15
for p in / /waf-sub-test /waf-sub-test/x; do
  curl -s -m 10 -o /dev/null -w "t2 $p -> %{http_code}\n" -H "Host: t2.pulsescdn.com" http://127.0.0.1$p
done
curl -s -m 10 -o /dev/null -w "awm /waf-sub-test -> %{http_code} (no WAF on this site)\n" -H "Host: awm.pulsescdn.com" http://127.0.0.1/waf-sub-test
