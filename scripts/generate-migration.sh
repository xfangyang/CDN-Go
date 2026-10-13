#!/bin/sh
# 只在本次创建的回环开发库中生成或检查迁移。 / Generate or check migrations only in this invocation's disposable loopback database.
set -eu
umask 077
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
service=admin
if [ "${1:-}" = "--service" ]; then
  [ "$#" -ge 2 ] || { printf "%s\n" "--service requires admin or license" >&2; exit 2; }
  service=$2
  shift 2
fi
case "$service" in admin|license) ;; *) printf "%s\n" "unknown migration service" >&2; exit 2 ;; esac
if [ "$#" -ne 1 ]; then
  printf '%s\n' 'usage: scripts/generate-migration.sh [--service admin|license] NAME|--check' >&2
  exit 2
fi
for tool in go docker git; do
  command -v "$tool" >/dev/null 2>&1 || { printf '%s\n' "migration generation requires $tool" >&2; exit 1; }
done
docker info >/dev/null
build_dir=$(mktemp -d "${TMPDIR:-/tmp}/cdn-go-migrategen.XXXXXX")
container_id=
cleanup() {
  status=$?
  trap - EXIT INT TERM
  if [ -n "$container_id" ]; then
    if ! docker rm -f "$container_id" >/dev/null; then status=1; fi
  fi
  rm -rf "$build_dir" || status=1
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
cd "$root/backend"
go build -o "$build_dir/migrategen" "./app/$service/service/cmd/migrategen"
# 此凭据只用于一次性空开发库，不能用于真实服务。 / This obvious fake credential belongs only to the disposable empty development database.
container_id=$(docker run -d --rm --publish 127.0.0.1::5432 \
  --tmpfs /var/lib/postgresql/data:rw,size=256m \
  --env POSTGRES_DB=cdn_go_migrate_dev \
  --env POSTGRES_USER=cdn_go_migrate_dev \
  --env POSTGRES_PASSWORD=Test-only-migration-development-password \
  postgres:17.11-alpine@sha256:b0f9560a2de083e2cc7382e75f808c7381a32852a7ec49117deedb300e552b24)
port=$(docker port "$container_id" 5432/tcp)
case "$port" in
  127.0.0.1:*) port=${port#127.0.0.1:} ;;
  *) printf '%s\n' 'development database is not bound to loopback' >&2; exit 1 ;;
esac
attempt=0
until docker exec "$container_id" pg_isready -q -U cdn_go_migrate_dev -d cdn_go_migrate_dev; do
  attempt=$((attempt + 1))
  if [ "$attempt" -ge 60 ]; then printf '%s\n' 'development PostgreSQL did not become ready' >&2; exit 1; fi
  sleep 1
done
export CDN_MIGRATION_DEV_URL="postgres://cdn_go_migrate_dev:Test-only-migration-development-password@127.0.0.1:$port/cdn_go_migrate_dev?sslmode=disable&search_path=public"
if [ "$1" = '--check' ]; then
  "$build_dir/migrategen" -check
else
  "$build_dir/migrategen" -name "$1"
fi
