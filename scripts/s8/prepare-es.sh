#!/bin/sh
# S8: add a TEST ONLY Elasticsearch to the prepared master host (node initialization needs it
# to create each node's log-shipping key). Usage: sh scripts/s8/prepare-es.sh <private-ip>
set -eu
[ "$(id -u)" -eq 0 ] || { echo "run as root" >&2; exit 1; }
[ "$#" -eq 1 ] || { echo "usage: $0 <private-ip>" >&2; exit 2; }
private_ip=$1
repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
state=${CDN_S8_STATE:-/opt/cdn-go-s8}
[ -f /etc/profile.d/cdn-go.sh ] && . /etc/profile.d/cdn-go.sh
[ -f "$state/admin-login.txt" ] || { echo "prepare the master first (prepare-master.sh)" >&2; exit 1; }
if [ -f "$state/es.env" ]; then echo "Elasticsearch already prepared"; exit 0; fi
umask 077
# An earlier failed attempt leaves a half-configured container: start from nothing.
docker rm -f cdn-s8-es >/dev/null 2>&1 || true
docker volume rm cdn-s8-es >/dev/null 2>&1 || true
export CDN_S8_STATE="$state" CDN_S8_SOURCE_ROOT="$repo_dir" CDN_S8_ES_ADDRESS="$private_ip"
(cd "$repo_dir/backend" && go test -count=1 -timeout 40m -tags integration,s8_testenv -run '^TestS8PrepareES$' ./tools/e2e/) > "$state/prepare-es.log" 2>&1 ||
  { tail -n 30 "$state/prepare-es.log" >&2; echo "ES preparation failed; log: $state/prepare-es.log" >&2; exit 1; }
for unit in cdn-s8-master-api cdn-s8-master-task; do
  grep -q '^CDN_MASTER_ES_URL=' "$state/$unit.env" || cat "$state/es.env" >> "$state/$unit.env"
done
systemctl restart cdn-s8-master-api cdn-s8-master-task
echo "Elasticsearch is running at https://$private_ip:9200 and the master was restarted (TEST ONLY)."
