#!/bin/sh
# owner approved repair test: move two programs aside (not deleted), run --repair, restore them if it fails
set -u
a=/opt/cdn-go/agent
nginx=/opt/cdn-go/edge/runtime/nginx/sbin/nginx
python3 -I - <<'PY'
import json, os
j = json.load(open("/opt/cdn-go/agent/install/ownership.json"))
for p in ("/opt/cdn-go/agent/install/components.json", "/opt/cdn-go/agent/bin/cdn-agent"):
    r = j["files"].get(p)
    s = os.lstat(p)
    print("ownership", os.path.basename(p), "recorded" if r else "missing", "inode matches" if r and r["inode"] == s.st_ino else "inode STALE")
PY
ca=$a/conf/communication-ca.pem
url=$(python3 -I -c 'import json;print(json.load(open("/opt/cdn-go/agent/conf/agent.yaml"))["master_url"])')
curl -fsS --cacert "$ca" -o /root/cdn-repair.sh "$url/agent/install.sh" || { echo "installer download failed"; exit 1; }
mv "$nginx" /root/nginx.aside && mv "$a/bin/cdn-agent" /root/cdn-agent.aside
echo "moved aside: nginx and cdn-agent"
start=$(date +%T); rc=0
sh /root/cdn-repair.sh --repair > /root/repair.log 2>&1 || rc=$?
echo "repair started $start ended $(date +%T) rc=$rc"
tail -6 /root/repair.log | sed -E 's/[A-Za-z0-9_+=-]{32,}/<masked>/g'
if [ ! -x "$nginx" ] || [ ! -x "$a/bin/cdn-agent" ]; then
  echo "programs not restored: putting the originals back"
  [ -e "$nginx" ] || cp -p /root/nginx.aside "$nginx"
  [ -e "$a/bin/cdn-agent" ] || cp -p /root/cdn-agent.aside "$a/bin/cdn-agent"
  systemctl start cdn-agent cdn-edge cdn-filebeat
fi
sleep 15
for u in cdn-agent cdn-edge cdn-filebeat; do printf '%s=%s ' "$u" "$(systemctl is-active $u)"; done; echo
"$a/bin/cdn-agent" --version | head -1
curl -sk -o /dev/null -w "local https code=%{http_code}\n" --resolve demo.pulsescdn.com:443:127.0.0.1 https://demo.pulsescdn.com/
echo REPAIR_DONE
