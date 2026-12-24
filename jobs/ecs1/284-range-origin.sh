# TEST origin B (8082): temporarily serve byte ranges and a 3.5 MB file, to verify sliced origin fetch
set -eu
d=/opt/s9-origin-b
[ -f $d/server.py.keep ] || cp -p $d/server.py $d/server.py.keep
python3 - <<'PY'
import hashlib
data=b''.join(hashlib.sha256(b'slice%d'%i).digest() for i in range(114688))  # 3670016 bytes
open('/opt/s9-origin-b/big.bin','wb').write(data)
print('big.bin', len(data), hashlib.sha256(data).hexdigest()[:16])
PY
cat > $d/server.py <<'PY'
import http.server, os, re, sys
class H(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    def do_HEAD(self): self.serve(False)
    def do_GET(self): self.serve(True)
    def serve(self, body):
        name = self.path.split("?")[0].lstrip("/")
        p = os.path.join("/opt/s9-origin-b", name)
        if name not in ("big.bin", "b.html") or not os.path.isfile(p):
            self.send_response(404); self.send_header("Content-Length", "0"); self.end_headers(); return
        data = open(p, "rb").read(); rng = self.headers.get("Range")
        sys.stderr.write("REQ %s range=%s\n" % (name, rng)); sys.stderr.flush()
        m = re.match(r"bytes=(\d+)-(\d*)$", rng or "")
        if m and int(m.group(1)) < len(data):
            a = int(m.group(1)); b = min(int(m.group(2) or len(data) - 1), len(data) - 1)
            part = data[a:b + 1]; self.send_response(206)
            self.send_header("Content-Range", "bytes %d-%d/%d" % (a, b, len(data)))
        else:
            part = data; self.send_response(200)
        self.send_header("Content-Length", str(len(part)))
        self.send_header("Content-Type", "application/octet-stream")
        self.send_header("Accept-Ranges", "bytes")
        self.send_header("ETag", '"slice-test-1"')
        self.send_header("Cache-Control", "public, max-age=600")
        self.end_headers()
        if body: self.wfile.write(part)
http.server.ThreadingHTTPServer(("0.0.0.0", 8082), H).serve_forever()
PY
systemctl restart cdn-s9-origin-b; sleep 2
systemctl is-active cdn-s9-origin-b
curl -s -m 5 -o /dev/null -D - -H "Range: bytes=1048576-2097151" http://127.0.0.1:8082/big.bin | grep -iE "^HTTP|content-range|content-length"
echo DONE
