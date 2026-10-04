#!/bin/sh
# M0-11A: write-only scaffold; execute locally only after M0-11B approval.
set -eu
bench_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
if [ "${1:-}" != --execute ]; then
  printf '%s\n' 'PLAN ONLY: after M0-11B approval, run on the approved build host:' \
    'edge/bench/build-no-lua.sh --execute sha256:<verified-M0-09-builder-image-ID> /absolute/empty/output-directory' \
    'Uses the verified builder and its fixed sources; disables both HTTP and stream Lua modules.' \
    'No build or Docker command was executed. No remote connection is implemented.'
  exit 0
fi
[ "$#" -eq 3 ] || { printf 'Expected --execute builder-image-ID output-directory\n' >&2; exit 2; }
case "$2" in sha256:*) ;; *) exit 2 ;; esac
[ "${#2}" -eq 71 ] || exit 2
case "${2#sha256:}" in *[!a-f0-9]*) exit 2 ;; esac
case "$3" in /*) ;; *) printf 'Output must be absolute.\n' >&2; exit 2 ;; esac
case "$3" in *:*|*'
'*) exit 2 ;; esac
[ -d "$3" ] && [ -z "$(ls -A "$3")" ] || { printf 'Output directory must exist and be empty.\n' >&2; exit 2; }
docker run --rm --platform linux/amd64 --entrypoint sh \
  -v "$bench_dir:/bench:ro" -v "$3:/out" "$2" /bench/build-no-lua-container.sh
