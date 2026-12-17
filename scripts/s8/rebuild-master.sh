#!/bin/sh
# S8 TEST ONLY: rebuild and restart the master binary from the current checkout.
# Usage: sh scripts/s8/rebuild-master.sh [state-dir]
# Reuses the already prepared web assets and the existing TEST ONLY license key.
set -eu
repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
state=${1:-/opt/cdn-go-s8}
export GOGC=${GOGC:-20} GOFLAGS=${GOFLAGS:--p=1}
# The verification key is public: derive it from the TEST ONLY signing key.
pub=$(openssl pkey -in "$state/license-test-only-signing.pem" -pubout -outform DER | tail -c 32 | base64 | tr '+/' '-_' | tr -d '=\n')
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
