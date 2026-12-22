# temporary empty web listener (auto-exits) to see whether the security group lets the port through
mkdir -p /tmp/empty-portcheck
nohup timeout 420 python3 -m http.server 8443 --directory /tmp/empty-portcheck >/dev/null 2>&1 &
sleep 2; ss -ltn | grep -c ':8443 '
