#!/bin/sh
# M0-09: each package gets its own Go/Testcontainers session and cleanup lifecycle.
set -eu
repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
packages=$(go -C "$repo_dir/backend" list -tags=integration ./...)
if [ -z "$packages" ]; then
  printf 'No packages found for integration verification.\n' >&2
  exit 1
fi
for package in $packages; do
  printf '\n+ go -C %s test -tags=integration -p 1 -count=1 %s\n' "$repo_dir/backend" "$package"
  go -C "$repo_dir/backend" test -tags=integration -p 1 -count=1 "$package"
done
