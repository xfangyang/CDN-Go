# a rolled-back upgrade left its journal at PREPARED, which refuses every later upgrade; set it aside (rename, nothing deleted)
j=/opt/cdn-go/agent/upgrades/active.json
echo "agent $(/opt/cdn-go/agent/bin/cdn-agent --version) journal $(python3 -I -c 'import json,sys;d=json.load(open(sys.argv[1]));print("phase",d.get("phase"),"target",d.get("payload",{}).get("target_id",d.get("payload",{}).get("TargetID")))' $j 2>/dev/null)"
systemctl list-units --all --no-legend 'cdn-agent-upgrade-*' | awk '{print $1, $3, $4}'
grep -q '"phase":"PREPARED"' $j && [ "$(/opt/cdn-go/agent/bin/cdn-agent --version)" = 0.8.9 ] || { echo 'not the stale case, nothing changed'; exit 0; }
for u in $(systemctl list-units --all --no-legend 'cdn-agent-upgrade-*' | awk '{print $1}'); do systemctl stop $u && echo "stopped $u"; done
mv -n $j $j.stale-20261222 && echo 'journal set aside'
sleep 3; echo "services: $(systemctl is-active cdn-agent cdn-edge | tr '\n' ' ')"
