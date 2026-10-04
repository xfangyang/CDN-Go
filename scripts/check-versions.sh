#!/bin/sh
# M0-12: read-only, offline version/lock consistency verification.
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
export PATH="$root/bin:$PATH"
exec python3 "$root/scripts/check-versions.py"
