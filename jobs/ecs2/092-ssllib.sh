find /opt/cdn-go/edge/runtime -path '*ngx/ssl*' | head; 
python3 - <<'EOF2'
p='/opt/cdn-go/edge/current/lua/cdn/tls_guard.lua'
s=open(p).read()
s=s.replace("    local loaded, ssl = pcall(require, 'ngx.ssl')\n","    local loaded, ssl = pcall(require, 'ngx.ssl')\n    ngx.log(ngx.ERR, 'TLSDBG require=', tostring(loaded), ' ', loaded and 'ok' or tostring(ssl))\n",1)
open(p,'w').write(s)
EOF2
kill -HUP $(pgrep -f 'nginx: master' | head -1); sleep 3
curl -sk -m 5 --resolve awm.pulsescdn.com:443:127.0.0.1 --interface 127.0.11.3 -o /dev/null -w '%{http_code}\n' https://awm.pulsescdn.com/rate/dbg
tail -n 100 /var/log/cdn-go/error.log | grep 'TLSDBG require' | tail -n 2 | cut -c1-500
