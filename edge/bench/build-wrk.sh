#!/bin/sh
# M0-11A: source-locked local build entry, never run by validation gates.
set -eu
bench_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
if [ "${1:-}" != --execute ]; then
  printf '%s\n' 'PLAN ONLY: after approval, obtain the archive URL and SHA256 from edge/bench/versions.lock.' \
    'edge/bench/build-wrk.sh --execute sha256:<verified-M0-09-builder-image-ID> /absolute/wrk-4.1.0.tar.gz /absolute/empty/output-directory' \
    'No download, build, service or benchmark was executed.'
  exit 0
fi
[ "$#" -eq 4 ] || exit 2
case "$2" in sha256:*) ;; *) exit 2 ;; esac
[ "${#2}" -eq 71 ] || exit 2
case "${2#sha256:}" in *[!a-f0-9]*) exit 2 ;; esac
for value in "$3" "$4"; do
  case "$value" in /*) ;; *) printf 'Paths must be absolute.\n' >&2; exit 2 ;; esac
  case "$value" in *:*|*'
'*) exit 2 ;; esac
done
[ -f "$3" ] || exit 2
[ -d "$4" ] && [ -z "$(ls -A "$4")" ] || { printf 'Output directory must exist and be empty.\n' >&2; exit 2; }
python3 - "$bench_dir" <<'PY'
import hashlib
import json
from pathlib import Path
import sys

bench = Path(sys.argv[1])
helper = json.loads((bench / 'versions.lock').read_text())['wrk']['bytecode_build']
if hashlib.sha256((bench / helper['helper']).read_bytes()).hexdigest() != helper['sha256']:
    raise SystemExit('Bytecode build helper SHA256 mismatch; stopped before Docker')
PY
docker run --rm --platform linux/amd64 --entrypoint sh \
  -v "$bench_dir:/bench:ro" -v "$3:/wrk.tar.gz:ro" -v "$4:/out" "$2" /bench/build-wrk-container.sh
