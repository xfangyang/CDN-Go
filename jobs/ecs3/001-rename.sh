#!/bin/sh
# All three new hosts were installed as ecs3: tell them apart and rename. Result paths are
# shared, so the job must print nothing (identical results merge) and report in a per-host file.
exec >/dev/null 2>&1
mem=$(awk '/^MemTotal/ {print $2}' /proc/meminfo)
ip=$(hostname -I | awk '{print $1}')
tag=$(printf '%s' "$ip" | tr . -)
if [ "$mem" -gt 6000000 ]; then name=ecs3; else name=node-$tag; fi
pub=$(curl -sf -m 5 http://100.100.100.200/latest/meta-data/eipv4)
[ -n "$pub" ] || pub=$(curl -sf -m 5 http://100.100.100.200/latest/meta-data/public-ipv4)
. /etc/os-release
dir=/opt/cdn-relay/repo/results/ecs3
mkdir -p "$dir"
printf 'name=%s private=%s public=%s cpus=%s mem_kb=%s disk=%s os=%s %s\n' "$name" "$ip" "$pub" "$(nproc)" "$mem" \
  "$(df -h / | awk 'NR==2 {print $2}')" "$PRETTY_NAME" "$(uname -m)" > "$dir/001-host-$tag.txt"
# Keep running long enough that every host has picked the job up before any result appears.
sleep 40
echo "$name" > /opt/cdn-relay/host
[ "$name" = ecs3 ] || systemd-run --on-active=60 systemctl restart cdn-relay
exit 0
