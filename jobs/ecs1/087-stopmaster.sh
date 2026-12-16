# S9: node keeps serving while the master is down (about 40 s, TEST ONLY).
systemctl stop cdn-s8-master-api cdn-s8-master-task
sleep 3
echo "master: $(systemctl is-active cdn-s8-master-api)"
for i in 1 2 3; do curl -s -m 10 -o /dev/null -w "http  code=%{http_code} ver=%{http_version}\n" http://awm.pulsescdn.com/; curl -s -m 10 --http2 -o /dev/null -w "https code=%{http_code} ver=%{http_version}\n" https://awm.pulsescdn.com/; sleep 5; done
systemctl start cdn-s8-master-api cdn-s8-master-task
sleep 60
echo "master after: $(systemctl is-active cdn-s8-master-api) $(systemctl is-active cdn-s8-master-task)"
curl -s -m 10 -o /dev/null -w "portal code=%{http_code} verify=%{ssl_verify_result}\n" https://user.47-237-111-116.sslip.io/
