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

run ./scripts/check-versions.sh
run python3 -m unittest discover -s scripts/tests -v
run python3 scripts/check-test-images.py
run ./scripts/check-license-install.sh --fixtures
run sh ./scripts/check-node-install.sh --fixtures
run sh ./scripts/check-master-install.sh --fixtures
run make build
run ./scripts/check-build.sh
run go -C backend build ./...
run go -C backend vet ./...
run go -C agent build ./...
run go -C agent vet ./...
(
  cd backend
  run golangci-lint run --config .golangci.yml --max-issues-per-linter=0 --max-same-issues=0 --build-tags=integration,agent_integration
)
(
  cd agent
  run golangci-lint run --config .golangci.yml --max-issues-per-linter=0 --max-same-issues=0 --build-tags=integration
)
run go -C backend test ./...
run go -C agent test -race -cover ./...
# M3-02's process acceptance uses the actual locked OpenResty package, including on clean CI.
run python3 edge/build/runtime.py
# Isolate package sessions as well as execution; retain all tests and assertions.
run ./scripts/check-integration.sh
run docker compose --env-file deploy/dev/.env.example -f deploy/dev/compose.yaml config --quiet
run make migrate-check
(
  cd backend/api
  run buf lint
)
run ./scripts/check-api-breaking.sh
run ./scripts/check-generated.sh
run pnpm --dir frontend/admin/vue-vben run lint
run pnpm --dir frontend/admin/vue-vben run check:type
run pnpm --dir frontend/admin/vue-vben test
run pnpm --dir frontend/admin/vue-vben exec playwright test

run ./scripts/check-edge.sh --if-changed
if python3 edge/build/runtime.py --cached-only; then
  printf '运行包缓存有效，Ubuntu 24.04 amd64 的 FFI/JA3 已随 Go 集成测试验证；六系统矩阵需 make check-full。\n'
else
  status=$?
  if [ "$status" -ne 3 ]; then exit "$status"; fi
fi
printf '六系统安装/运行包与 ES/Filebeat 的完整扩展矩阵：未运行（需 make check-full）。\n'
printf 'make check: 全部通过。\n'
