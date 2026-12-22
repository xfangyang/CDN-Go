# run the stopped upgrade-recovery process once more; the master now tells it to stop. Nothing is deleted.
u=cdn-agent-upgrade-9.service
[ "$(systemctl show $u -p ActiveState --value)" = failed ] || { echo 'unit is not in the failed state, nothing changed'; exit 0; }
systemctl reset-failed $u
if [ "$(systemctl show $u -p LoadState --value)" = loaded ]; then systemctl start $u; else
  systemd-run --quiet --unit=cdn-agent-upgrade-9 --property=Restart=on-failure --property=RestartSec=1 /opt/cdn-go/agent/upgrades/9/previous --upgrade-recover --config /opt/cdn-go/agent/conf/agent.yaml; fi
sleep 8
systemctl show $u -p ActiveState -p Result | tr '\n' ' '; echo
python3 -I -c 'import json;print("journal", json.load(open("/opt/cdn-go/agent/upgrades/active.json"))["phase"])'
journalctl -u $u --no-pager -o short-iso --since -1min 2>/dev/null | sed -E 's/[A-Za-z0-9+\/_-]{40,}/***/g' | tail -4 | cut -c1-200
