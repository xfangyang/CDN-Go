#!/bin/sh
# S8 TEST ONLY: rebuild and restart the master binary from the current checkout.
# Usage: sh scripts/s8/rebuild-master.sh [state-dir]
# Rebuilds the web portals (node_modules must already be installed) and reuses the existing TEST ONLY license key.
set -eu
repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
state=${1:-/opt/cdn-go-s8}
export GOGC=${GOGC:-20} GOFLAGS=${GOFLAGS:--p=1}
# Rebuild the web portals first, otherwise the binary embeds the previous (stale) pages.
"$repo_dir/scripts/build.sh" --prepare-web > "$state/web-build.log" 2>&1 ||
  { tail -n 30 "$state/web-build.log" >&2; echo "frontend build failed; log: $state/web-build.log" >&2; exit 1; }
# The verification key is public: saved at preparation, or derived from the TEST ONLY signing key.
if [ -f "$state/license-verify-key" ]; then
  pub=$(cat "$state/license-verify-key")
else
  pub=$(openssl pkey -in "$state/license-test-only-signing.pem" -pubout -outform DER | tail -c 32 | base64 | tr '+/' '-_' | tr -d '=\n')
fi
tmp=$(mktemp "$state/bin/.cdn-master.XXXXXX")
trap 'rm -f "$tmp"' EXIT
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C "$repo_dir/backend" build -tags=production -trimpath \
  -ldflags="-s -w -X cdn-go/pkg/licenseclient.VerificationKey=$pub" -o "$tmp" ./app/admin/service/cmd/server
chmod 0700 "$tmp"
mv "$tmp" "$state/bin/cdn-master"
trap - EXIT
# The new binary refuses to start with pending migrations: apply them first (same environment file as the service).
set -a
. "$state/cdn-s8-master-api.env"
set +a
"$state/bin/cdn-master" migrate --conf "$state/master-configs"
systemctl restart cdn-s8-master-api cdn-s8-master-task
echo "master rebuilt and restarted (TEST ONLY)"
