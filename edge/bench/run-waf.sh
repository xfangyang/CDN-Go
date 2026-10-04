#!/bin/sh
# M0-11A: four future M7 scenarios; execution refuses the absent WAF pipeline.
set -eu
bench_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
exec python3 "$bench_dir/bench.py" run-waf "$@"
