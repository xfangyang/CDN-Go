#!/bin/sh
# M0-11A: read-only host collection is also gated by explicit --execute.
set -eu
bench_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
exec python3 "$bench_dir/bench.py" collect-host "$@"
