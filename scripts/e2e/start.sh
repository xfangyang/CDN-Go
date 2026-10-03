#!/bin/sh
# M0-08: embedded production portals and isolated development test portals.
set -eu
umask 077

root=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
for tool in go docker pnpm make; do
  command -v "$tool" >/dev/null 2>&1 || {
    printf '%s\n' "E2E requires $tool on PATH" >&2
    exit 1
  }
done
docker info >/dev/null

build_dir=$(mktemp -d "${TMPDIR:-/tmp}/cdn-go-e2e-build.XXXXXX")
cleanup() {
  rm -rf "$build_dir"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

cd "$root/backend"
go build -o "$build_dir/fixture" ./tools/e2e
# Transfer signal handling and ownership of the compiler output to the helper.
trap - EXIT INT TERM
exec "$build_dir/fixture" "$root" "$build_dir"
