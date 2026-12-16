cat > /opt/s9-origin-b/server.py <<'PY'
import http.server, functools
class H(http.server.SimpleHTTPRequestHandler):
    def end_headers(self):
        self.send_header("Cache-Control", "public, max-age=60")
        super().end_headers()
http.server.ThreadingHTTPServer(("0.0.0.0", 8082), functools.partial(H, directory="/opt/s9-origin-b")).serve_forever()
PY
cat > /etc/systemd/system/cdn-s9-origin-b.service <<'UNIT'
[Unit]
Description=S9 TEST origin B
After=network.target
[Service]
ExecStart=/usr/bin/python3 /opt/s9-origin-b/server.py
Restart=always
[Install]
WantedBy=multi-user.target
UNIT
systemctl daemon-reload && systemctl enable --now cdn-s9-origin-b
sleep 2
curl -s -m 5 http://127.0.0.1:8082/b.html; curl -s -m 5 http://127.0.0.1:8081/b.html
