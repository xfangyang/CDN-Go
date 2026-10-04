#!/bin/sh
# M0-09: expensive verification is explicit and additional to the daily gate.
set -eu
repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$repo_dir"
make check
make edge-build
CDN_CHECK_FULL=1 go -C backend test -tags=integration -count=1 -v ./internal/integration/edge
# U-006: from M0-10 onward a missing ES verification entry must fail closed.
if [ ! -x scripts/check-es-probe.sh ]; then
  printf 'ES/Filebeat 验证入口缺失。\n' >&2
  exit 1
fi
scripts/check-es-probe.sh
printf 'make check-full: 日常门禁、六系统 FFI/JA3、ES/Filebeat 全部通过。\n'
