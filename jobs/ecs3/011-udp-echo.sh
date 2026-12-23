#!/bin/sh
# rehearsal: temporary UDP echo origin on the private address; stops by itself after 15 minutes
systemd-run --quiet --unit=reh-udp-echo --property=RuntimeMaxSec=900 python3 -c '
import socket
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
s.bind(("172.31.192.5", 9999))
while True:
    d, a = s.recvfrom(2048)
    s.sendto(b"echo:" + d, a)
'
sleep 2
echo "unit=$(systemctl is-active reh-udp-echo)"
ss -lun | grep -c ':9999 ' | sed 's/^/listening 9999: /'
echo ECHO_DONE
