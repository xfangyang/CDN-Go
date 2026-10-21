#!/bin/sh
# M0-11B: offline version/link/configuration checks only; never invoked by make check.
set -eu
bench_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
if [ "${1:-}" != --execute ]; then
  printf '%s\n' 'PLAN ONLY: edge/bench/check-local.sh --execute /absolute/kit /absolute/new-evidence-directory' \
    'Uses the locked Ubuntu 24.04 amd64 image with --network none, no published ports and nginx -t only.'
  exit 0
fi
[ "$#" -eq 3 ] || exit 2
for value in "$2" "$3"; do
  case "$value" in /*) ;; *) exit 2 ;; esac
  case "$value" in *[!A-Za-z0-9_./+-]*|*/../*|*/..) exit 2 ;; esac
done
python3 "$bench_dir/package-local.py" --verify "$2"
image=$(python3 - "$2/edge/images.lock.json" <<'PY'
import json
import sys
print(next(item['image'] for item in json.load(open(sys.argv[1]))['runtime_matrix']
           if item['name'] == 'ubuntu:24.04'))
PY
)
mkdir "$3"
docker run --rm --pull=never --platform linux/amd64 --network none --read-only \
  --tmpfs /validation:rw,exec --mount "type=bind,source=$2,target=/kit,readonly" \
  --mount "type=bind,source=$3,target=/evidence" --entrypoint sh "$image" \
  /kit/edge/bench/check-local-container.sh > "$3/container.txt" 2>&1 || {
    cat "$3/container.txt" >&2
    for report in "$3"/*-test.txt; do
      if [ -f "$report" ]; then cat "$report" >&2; fi
    done
    exit 1
  }
cat "$3/container.txt"
printf 'Local build/configuration checks passed; no performance measurement or remote connection.\n'
