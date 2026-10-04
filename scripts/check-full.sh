#!/bin/sh
# M0-09: expensive verification is explicit and additional to the daily gate.
set -eu
repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$repo_dir"
make check
make edge-build
CDN_CHECK_FULL=1 go -C backend test -tags=integration -count=1 -v ./internal/integration/edge
# U-006: M0-10 replaces this explicit milestone boundary with a mandatory ES gate.
printf 'ES/Filebeat：未运行（M0-10 接入）。\n'
printf 'make check-full: M0-09 范围全部通过。\n'
