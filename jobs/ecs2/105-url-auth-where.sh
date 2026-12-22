# is the rule live, and which files hold the policy (names only)
H="-H Host:t2.pulsescdn.com"
curl -s -m 8 -o /dev/null -w "/ -> %{http_code}\n" $H http://127.0.0.1/
curl -s -m 8 -o /dev/null -w "/auth-test/file.txt unsigned -> %{http_code}\n" $H http://127.0.0.1/auth-test/file.txt
grep -rlI --devices=skip -e URL_AUTH /opt/cdn-go /var/lib/cdn-go* 2>/dev/null | head -8
echo "--- files changed in the last hour:"
find /opt/cdn-go -type f -mmin -60 -not -path '*/logs/*' 2>/dev/null | head -12
tail -n 3 /var/log/cdn-go/error.log 2>/dev/null | cut -c1-160 | sed -E 's/(sign|secret)=[^ &"]+/\1=***/g'
