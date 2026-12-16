# S9 测试源站：8081 端口，带缓存头，页面内容在 /opt/s9-origin/index.html，可随时修改。
mkdir -p /opt/s9-origin
[ -f /opt/s9-origin/index.html ] || echo "S9 origin v1 $(date -u +%FT%TZ)" > /opt/s9-origin/index.html
cat > /opt/s9-origin/server.py <<'PY'
import http.server, functools
class H(http.server.SimpleHTTPRequestHandler):
    def end_headers(self):
        self.send_header("Cache-Control", "public, max-age=60")
        super().end_headers()
http.server.ThreadingHTTPServer(("0.0.0.0", 8081), functools.partial(H, directory="/opt/s9-origin")).serve_forever()
PY
cat > /etc/systemd/system/cdn-s9-origin.service <<'UNIT'
[Unit]
Description=CDN-Go S9 test origin
After=network.target
[Service]
ExecStart=/usr/bin/python3 /opt/s9-origin/server.py
Restart=always
[Install]
WantedBy=multi-user.target
UNIT
systemctl daemon-reload && systemctl enable --now cdn-s9-origin
sleep 2
curl -sSI http://127.0.0.1:8081/ | head -5; curl -sS http://127.0.0.1:8081/
