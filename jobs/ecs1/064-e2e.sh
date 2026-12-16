dig +short +time=5 awm.pulsescdn.com @8.8.8.8
for i in 1 2; do curl -s -m 10 -D - -o /dev/null http://awm.pulsescdn.com/ | grep -i "HTTP/\|x-cache\|via\|server"; echo ---; done
curl -s -m 10 http://awm.pulsescdn.com/ | head -3
