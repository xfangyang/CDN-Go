# which agent is running and which logger it wrote (versions, paths, counts only)
pid=$(systemctl show -p MainPID --value cdn-agent)
echo "running exe: $(readlink /proc/$pid/exe) version: $(/proc/$pid/exe --version 2>/dev/null) since: $(ps -o lstart= -p $pid)"
echo "binary carries the fix: $(grep -ac "cdn.cc.url_auth').names(resource.cc)" /proc/$pid/exe)"
for v in 33 34; do f=/opt/cdn-go/agent/bundles/$v/runtime/lua/cdn/logger.lua
  [ -f $f ] && echo "bundle $v: $(stat -c '%y' $f | cut -c1-19) lines $(wc -l < $f) url_auth $(grep -c url_auth $f) sha $(sha256sum $f | cut -c1-12)"; done
