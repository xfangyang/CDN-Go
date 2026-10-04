#!/bin/sh
# M0-10: ES validation is mandatory in check-full, never in the daily gate.
set -eu
repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
CDN_CHECK_ES=1 go -C "$repo_dir/backend" test -tags=integration -count=1 -timeout=20m -v ./internal/integration/es
