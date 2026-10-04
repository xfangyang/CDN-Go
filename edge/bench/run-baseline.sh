#!/bin/sh
# M0-11A: never connect to a target just because an address was supplied.
set -eu
bench_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
exec python3 "$bench_dir/bench.py" run-baseline "$@"
