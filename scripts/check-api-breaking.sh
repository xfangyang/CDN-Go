#!/bin/sh
# M1-09: compare with the committed M1 contract, never with regenerated working files.
set -eu
repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
IFS= read -r baseline < "$repo_dir/backend/api/buf-breaking-baseline.txt"
case "$baseline" in
  *[!0-9a-f]*|'') printf 'Invalid API baseline commit.\n' >&2; exit 1 ;;
esac
[ "${#baseline}" -eq 40 ] || exit 1
git -C "$repo_dir" cat-file -e "$baseline^{commit}"
git -C "$repo_dir" merge-base --is-ancestor "$baseline" HEAD
git -C "$repo_dir" cat-file -e "$baseline:backend/api/buf.yaml"
cd "$repo_dir/backend/api"
exec buf breaking --against "../../.git#ref=$baseline,subdir=backend/api"
