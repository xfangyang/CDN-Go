# the 443 front replaced the 8081 license front, so give the test origin its port back
systemctl enable --now cdn-s9-origin 2>&1 | tail -1
sleep 2
systemctl is-active cdn-s9-origin cdn-s8-front cdn-s8-master-api cdn-s8-master-task cdn-s8-license-api
curl -s -m 5 -o /dev/null -w "origin 8081 code=%{http_code}\n" http://127.0.0.1:8081/
