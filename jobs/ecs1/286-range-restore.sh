# restore TEST origin B to its original server and remove the temporary big file
set -eu
d=/opt/s9-origin-b
cp -p $d/server.py.keep $d/server.py && rm -f $d/server.py.keep $d/big.bin
systemctl restart cdn-s9-origin-b; sleep 2
systemctl is-active cdn-s9-origin-b; ls $d | tr '\n' ' '; echo
curl -s -m 5 -o /dev/null -w "%{http_code}\n" http://127.0.0.1:8082/b.html
echo DONE
