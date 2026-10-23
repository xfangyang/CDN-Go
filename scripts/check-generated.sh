#!/usr/bin/env bash
# M0-02 / U-004: compare regeneration with current files, including uncommitted work.
set -euo pipefail
shopt -s nullglob

repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
export PATH="$repo_dir/bin:$PATH"
export GOWORK=off
for tool in git go gow buf ent protoc protoc-gen-go protoc-gen-go-grpc protoc-gen-go-http \
  protoc-gen-go-errors protoc-gen-validate protoc-gen-go-redact protoc-gen-openapi \
  protoc-gen-typescript-http; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    printf 'Missing %s; run scripts/install-generation-tools.sh first.\n' "$tool" >&2
    exit 1
  fi
done

temp_dir=$(mktemp -d "${TMPDIR:-/tmp}/cdn-go-generated.XXXXXX")
# macOS exposes /var through a symlink to /private/var. Ent passes absolute
# schema paths to Go, whose module checks require the same physical spelling.
temp_dir=$(CDPATH= cd -- "$temp_dir" && pwd -P)
trap 'rm -rf "$temp_dir"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP
work_dir=$temp_dir/work
before_dir=$temp_dir/before
mkdir -p "$work_dir"

# Copy current tracked and non-ignored new files. Deleted tracked files stay
# deleted; node_modules, build outputs and developer caches are not copied.
git -C "$repo_dir" ls-files --cached --others --exclude-standard -z -- \
  backend frontend/admin/vue-vben agent edge |
  while IFS= read -r -d '' relative_path; do
    source_path=$repo_dir/$relative_path
    if [ -f "$source_path" ] || [ -L "$source_path" ]; then
      mkdir -p "$(dirname -- "$work_dir/$relative_path")"
      cp -pP "$source_path" "$work_dir/$relative_path"
    fi
  done
cp -R "$work_dir" "$before_dir"

# Build the adapter from the copied sources, so an old installed binary cannot
# hide a change to the descriptor-based TypeScript JSON contract.
mkdir -p "$temp_dir/bin"
go -C "$work_dir/backend" build -trimpath -o "$temp_dir/bin/protoc-gen-typescript-http-json" ./tools/protoc-gen-typescript-http-json
export PATH="$temp_dir/bin:$PATH"

# gow api covers every retained Buf template (Go, TypeScript and OpenAPI).
# Generation runs only in the disposable copy. Fixed gow ent cannot enable
# sql/execquery, so use the repository Makefile for the complete Ent feature set.
(
  cd "$work_dir/backend"
  gow api
  go run ./tools/edgeassets
  for schema_dir in app/*/service/internal/data/ent/schema; do
    service_name=${schema_dir#app/}
    service_name=${service_name%%/*}
    make -C "app/$service_name/service" ent
  done
)

{
  printf '%s\n' backend/api/gen/go backend/go.mod backend/go.sum
  for tree in "$before_dir" "$work_dir"; do
    for output in \
      "$tree"/backend/app/*/service/internal/data/ent \
      "$tree"/backend/app/*/service/cmd/server/assets/openapi.* \
      "$tree"/backend/app/admin/service/internal/server/agentassets \
      "$tree"/agent/internal/assets \
      "$tree"/backend/pkg/edgepages \
      "$tree"/frontend/admin/vue-vben/apps/*/src/api/generated \
      "$tree"/frontend/admin/vue-vben/packages/cdn-api/src/generated; do
      if [ -e "$output" ]; then
        printf '%s\n' "${output#"$tree"/}"
      fi
    done
  done
} | LC_ALL=C sort -u > "$temp_dir/outputs"

changed=0
while IFS= read -r output; do
  if ! diff -ru "$before_dir/$output" "$work_dir/$output"; then
    printf 'Regeneration changed %s\n' "$output" >&2
    changed=1
  fi
done < "$temp_dir/outputs"
if [ "$changed" -ne 0 ]; then
  printf 'Generated files differ from current sources; regenerate and review the changes.\n' >&2
  exit 1
fi
printf 'Generated Go, Ent, TypeScript, OpenAPI and Agent edge assets match the current working files.\n'
