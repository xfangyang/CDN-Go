#!/bin/sh
set -eu
edge_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
exec python3 "$edge_dir/build/fetch.py" "$@"
