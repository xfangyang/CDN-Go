#!/bin/sh
# M0-11A: print a plan unless a separately approved local --execute is supplied.
set -eu
bench_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
exec python3 "$bench_dir/bench.py" prepare "$@"
