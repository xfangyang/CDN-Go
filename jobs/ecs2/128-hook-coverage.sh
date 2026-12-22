# read only: every configuration file with an ssl listener must also carry the ClientHello callback, one per ssl server
cd /opt/cdn-go/agent/bundles/38/runtime/conf || exit 1
for f in $(grep -rlE "listen [^;]* ssl" . ); do
  echo "$f ssl_servers=$(awk '/^[[:space:]]*server[[:space:]]*\{/{n++} /listen [^;]* ssl/{s[n]=1} END{print length(s)}' $f) hooks=$(grep -o 'ssl_client_hello_by_lua' $f | wc -l)"
done
echo END
