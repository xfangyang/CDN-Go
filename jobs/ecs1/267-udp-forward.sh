#!/bin/sh
# read-only: send test datagrams through both nodes' UDP forward and read the echo
sleep 10
python3 -I - <<'PY'
import socket
for host in ('47.237.130.143', '47.237.123.50'):
    ok = 0
    for i in range(5):
        s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        s.settimeout(4)
        msg = b'udp-%d' % i
        try:
            s.sendto(msg, (host, 20002))
            ok += s.recvfrom(2048)[0] == b'echo:' + msg
        except OSError as e:
            print(host, type(e).__name__)
        s.close()
    print(host, 'udp 20002 echoed', ok, 'of 5')
PY
echo UDP_DONE
