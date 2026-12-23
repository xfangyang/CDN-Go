#!/bin/sh
# S8: prepare a TEST ONLY master + license center on one Linux host (ECS-1).
# Usage: sh scripts/s8/prepare-master.sh <public-ip> <private-ip>
# Generates every key, certificate, password and activation code locally;
# nothing secret is printed. Refuses to run twice on the same state directory.
#
# Rehearsal of a customer install: set CDN_S8_VENDOR_LICENSE_URL and
# CDN_S8_VENDOR_LICENSE_KEY (the public verification key, base64url) to use an
# existing license center. No local license center is started, the master stays
# unactivated and the administrator keeps the initial password.
set -eu

[ "$(id -u)" -eq 0 ] || { echo "run as root" >&2; exit 1; }
[ "$#" -eq 2 ] || { echo "usage: $0 <public-ip> <private-ip>" >&2; exit 2; }
public_ip=$1
private_ip=$2
repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
state=${CDN_S8_STATE:-/opt/cdn-go-s8}
version=${CDN_S8_VERSION:-0.8.0}
filebeat_version=9.5.4
dashed=$(printf '%s' "$public_ip" | tr . -)
admin_domain=${CDN_S8_ADMIN_DOMAIN:-admin.$dashed.sslip.io}
user_domain=${CDN_S8_USER_DOMAIN:-user.$dashed.sslip.io}
comm_url=${CDN_S8_COMM_URL:-https://$private_ip:18443}
vendor_url=${CDN_S8_VENDOR_LICENSE_URL:-}
if [ -n "$vendor_url" ]; then
  [ -n "${CDN_S8_VENDOR_LICENSE_KEY:-}" ] || { echo "CDN_S8_VENDOR_LICENSE_KEY is required with CDN_S8_VENDOR_LICENSE_URL" >&2; exit 2; }
  databases=cdn_master
  units="cdn-s8-master-api cdn-s8-master-task"
else
  databases="cdn_master cdn_license"
  units="cdn-s8-license-api cdn-s8-master-api cdn-s8-master-task"
fi
[ -f /etc/profile.d/cdn-go.sh ] && . /etc/profile.d/cdn-go.sh

if [ -e "$state/admin-login.txt" ]; then
  echo "S8 environment already prepared in $state; refusing to prepare it again" >&2
  exit 1
fi
umask 077
# A failed earlier attempt left no login file: discard its partial output, keep downloads.
if [ -d "$state" ]; then
  find "$state" -mindepth 1 -maxdepth 1 ! -name cache ! -name postgres-password ! -name postgres.env -exec rm -rf {} +
fi
mkdir -p "$state/cache"
chmod 700 "$state"

runtime=$(ls "$repo_dir"/dist/edge/cdn-openresty-*-linux-amd64.tar.gz 2>/dev/null | tail -n 1)
[ -n "$runtime" ] || { echo "edge runtime missing: build it first (edge/build/build.sh)" >&2; exit 1; }

echo "== Filebeat $filebeat_version"
filebeat=$state/cache/filebeat-$filebeat_version-linux-x86_64.tar.gz
if [ ! -f "$filebeat" ]; then
  base=https://artifacts.elastic.co/downloads/beats/filebeat/filebeat-$filebeat_version-linux-x86_64.tar.gz
  curl -fsSL --proto '=https' -o "$filebeat.part" "$base"
  curl -fsSL --proto '=https' -o "$filebeat.sha512" "$base.sha512"
  expected=$(cut -d ' ' -f1 "$filebeat.sha512")
  actual=$(sha512sum "$filebeat.part" | cut -d ' ' -f1)
  [ "$expected" = "$actual" ] || { echo "Filebeat digest mismatch" >&2; exit 1; }
  mv "$filebeat.part" "$filebeat"
fi

echo "== PostgreSQL and Redis (Docker, loopback only)"
images=$repo_dir/deploy/dev/images.lock.json
pg_image=$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1]))["images"]["library/postgres"]["reference"])' "$images")
redis_image=$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1]))["images"]["library/redis"]["reference"])' "$images")
if [ ! -f "$state/postgres-password" ]; then
  head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n' > "$state/postgres-password"
fi
pg_password=$(cat "$state/postgres-password")
if ! docker inspect cdn-s8-postgres >/dev/null 2>&1; then
  printf 'POSTGRES_USER=cdn\nPOSTGRES_PASSWORD=%s\nPOSTGRES_DB=cdn_master\n' "$pg_password" > "$state/postgres.env"
  docker run -d --name cdn-s8-postgres --restart unless-stopped --env-file "$state/postgres.env" \
    -p 127.0.0.1:5432:5432 -v cdn-s8-postgres:/var/lib/postgresql/data "$pg_image" >/dev/null
fi
if ! docker inspect cdn-s8-redis >/dev/null 2>&1; then
  docker run -d --name cdn-s8-redis --restart unless-stopped -p 127.0.0.1:6379:6379 \
    -v cdn-s8-redis:/data "$redis_image" redis-server --appendonly yes >/dev/null
fi
i=0
until docker exec cdn-s8-postgres pg_isready -U cdn -d cdn_master >/dev/null 2>&1; do
  i=$((i + 1)); [ "$i" -lt 60 ] || { echo "PostgreSQL did not start" >&2; exit 1; }; sleep 1
done
sleep 2
# Never prepared (no login file): recreate both TEST ONLY databases empty.
for db in $databases; do
  docker exec cdn-s8-postgres psql -U cdn -d postgres -qc "DROP DATABASE IF EXISTS $db WITH (FORCE)"
  docker exec cdn-s8-postgres psql -U cdn -d postgres -qc "CREATE DATABASE $db"
done

echo "== Frontend dependencies"
# The repository .npmrc points at a mainland China mirror; use the official registry from overseas hosts.
# pnpm 11 ignores npm_config_* variables here, so pass the settings as flags.
registry=${CDN_S8_NPM_REGISTRY:-https://registry.npmjs.org/}
attempt=1
until pnpm --dir "$repo_dir/frontend/admin/vue-vben" install --frozen-lockfile --registry="$registry" --fetch-timeout=600000 --fetch-retries=5 > "$state/pnpm-install.log" 2>&1; do
  [ "$attempt" -lt 3 ] || { tail -n 30 "$state/pnpm-install.log" >&2; echo "pnpm install failed; log: $state/pnpm-install.log" >&2; exit 1; }
  attempt=$((attempt + 1)); echo "pnpm install retry $attempt"; sleep 10
done

echo "== Frontend portals (slow on small hosts; later steps reuse the turbo cache)"
"$repo_dir/scripts/build.sh" --prepare-web > "$state/web-build.log" 2>&1 ||
  { tail -n 30 "$state/web-build.log" >&2; echo "frontend build failed; log: $state/web-build.log" >&2; exit 1; }

echo "== Build, sign node release, migrate, activate (takes several minutes)"
# 3.5 GB hosts thrash compiling the large generated Ent package: collect garbage aggressively and compile one package at a time.
export GOGC=${GOGC:-20} GOFLAGS="${GOFLAGS:-} -p=1"
export CDN_S8_STATE="$state" CDN_S8_SOURCE_ROOT="$repo_dir" CDN_S8_VERSION="$version"
export CDN_S8_DSN="postgres://cdn:$pg_password@127.0.0.1:5432/cdn_master?sslmode=disable"
[ -n "$vendor_url" ] || export CDN_S8_LICENSE_DSN="postgres://cdn:$pg_password@127.0.0.1:5432/cdn_license?sslmode=disable"
export CDN_S8_REDIS=127.0.0.1:6379 CDN_S8_ADMIN_DOMAIN="$admin_domain" CDN_S8_USER_DOMAIN="$user_domain"
export CDN_S8_COMM_URL="$comm_url" CDN_S8_CERT_IPS="$public_ip,$private_ip"
export CDN_S8_RUNTIME="$runtime" CDN_S8_FILEBEAT="$filebeat"
(cd "$repo_dir/backend" && go test -count=1 -timeout 180m -tags integration,s8_testenv -run '^TestS8PrepareTestEnvironment$' ./tools/e2e/) > "$state/prepare.log" 2>&1 ||
  { tail -n 40 "$state/prepare.log" >&2; echo "prepare failed; full log: $state/prepare.log" >&2; exit 1; }
unset CDN_S8_DSN CDN_S8_LICENSE_DSN

echo "== systemd services"
for unit in $units; do
  install -m 0644 "$state/systemd/$unit.service" "/etc/systemd/system/$unit.service"
done
systemctl daemon-reload
# shellcheck disable=SC2086
systemctl enable --now $units
i=0
until curl -fsS --noproxy '*' -o /dev/null --cacert "$state/master-tls/test-only-ca.pem" --resolve "$admin_domain:443:127.0.0.1" "https://$admin_domain/api/admin/v1/captcha"; do
  i=$((i + 1)); [ "$i" -lt 60 ] || { echo "master did not become ready; see: journalctl -u cdn-s8-master-api" >&2; exit 1; }; sleep 2
done

ca_sha=$(cat "$state/node-bootstrap/communication-ca.sha256")
echo
echo "S8 master is running (TEST ONLY)."
echo "Admin portal:  https://$admin_domain/admin/"
echo "User portal:   https://$user_domain/"
echo "Login details: cat $state/admin-login.txt   (root only; do not paste the password anywhere)"
[ -z "$vendor_url" ] || echo "Not activated: sign in, change the initial password, then enter an activation code from $vendor_url"
echo "Node communication URL: $comm_url"
echo "Communication CA SHA-256: $ca_sha"
echo "Node bootstrap files: $state/node-bootstrap/ (communication-ca.pem, release-public.pem; both public)"
