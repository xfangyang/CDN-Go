#!/bin/sh
# Run the same complete gate locally and in CI; never rewrite source files.
set -eu

repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$repo_dir"
export PATH="$repo_dir/bin:$PATH"

run() {
  printf '\n+ %s\n' "$*"
  "$@"
}

run go -C backend build ./...
run go -C backend vet ./...
(
  cd backend
  run golangci-lint run --config .golangci.yml --max-issues-per-linter=0 --max-same-issues=0 --build-tags=integration
)
run go -C backend test ./...
# Serialize Docker test packages to avoid shared reaper creation races.
# Concurrency tests inside each package still run with their original assertions.
run go -C backend test -tags=integration -p 1 -count=1 ./...
run docker compose --env-file deploy/dev/.env.example -f deploy/dev/compose.yaml config --quiet
run make migrate-check
(
  cd backend/api
  run buf lint
)
run ./scripts/check-generated.sh
run pnpm --dir frontend/admin/vue-vben run lint
run pnpm --dir frontend/admin/vue-vben run check:type
run pnpm --dir frontend/admin/vue-vben test
run pnpm --dir frontend/admin/vue-vben run build
run pnpm --dir frontend/admin/vue-vben exec playwright test

if [ -d edge ] && [ -n "$(find edge -type f -name '*.lua' -print -quit)" ]; then
  printf 'Lua sources exist; add their syntax, lint and tests to this gate.\n' >&2
  exit 1
fi
printf '\nLua: 不适用（仓库尚无节点 Lua 代码）。\n'
printf 'make check: 全部通过。\n'
