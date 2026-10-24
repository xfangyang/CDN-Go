#!/bin/sh
# M4-01: credentials are read only from the environment by the Go probe.
set -eu
if [ "$#" -gt 1 ]; then
  printf '%s\n' 'usage: huaweicloud.sh [check|roundtrip]' >&2
  exit 2
fi
task_repo=$(CDPATH= cd -- "$(dirname -- "$0")/../../.." && pwd)
exec go -C "$task_repo/backend" run ./tools/dnsproviderprobe "huaweicloud" "${1:-check}"
