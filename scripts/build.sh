#!/bin/sh
# M0-08: build production portals before compiling self-contained executables.
set -eu

repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
case "${1:-}" in
  ""|--prepare-web|--native) ;;
  *) printf 'Usage: %s [--prepare-web|--native]\n' "$0" >&2; exit 2 ;;
esac
if [ "$#" -gt 1 ]; then
  printf 'Usage: %s [--prepare-web|--native]\n' "$0" >&2
  exit 2
fi

# Section 15.7: a release build stamps its version into every program.
version=${VERSION:-}
version_flag=
if [ -n "$version" ]; then
  case "$version" in [!0-9A-Za-z]*|*[!0-9A-Za-z._+-]*) printf 'Invalid VERSION\n' >&2; exit 2 ;; esac
  [ "${#version}" -le 128 ] || { printf 'Invalid VERSION\n' >&2; exit 2; }
  version_flag=" -X main.version=$version"
fi

# The preparer runs on the build host, even when compiling Linux releases.
build_host_os=$(go env GOHOSTOS)
build_host_arch=$(go env GOHOSTARCH)
GOOS="$build_host_os" GOARCH="$build_host_arch" go -C "$repo_dir/backend" run ./tools/webassets "$repo_dir"
if [ "${1:-}" = --prepare-web ]; then
  exit 0
fi

# Section 15.1: supported delivery target is Linux x86_64, with CGO disabled.
build_target_os=linux
build_target_arch=amd64
build_cgo=0
master_build_tags=production
license_verify_key=${CDN_LICENSE_VERIFY_KEY:-}
if [ -n "$license_verify_key" ]; then
  case "$license_verify_key" in *[!A-Za-z0-9_-]*) printf "Invalid license verification public key\n" >&2; exit 1 ;; esac
  [ "${#license_verify_key}" -eq 43 ] || { printf "Invalid license verification public key length\n" >&2; exit 1; }
fi
if [ -z "$license_verify_key" ]; then
  printf "License verification key is not configured; this build cannot accept grants and remains unactivated/read-only.\n"
fi
output_dir=$repo_dir/dist
if [ "${1:-}" = --native ]; then
  build_target_os=$build_host_os
  build_target_arch=$build_host_arch
  output_dir=$repo_dir/dist/native
  master_build_tags=development
  # GoWind's pinned CPU sampler needs CGO on Darwin. This output is for local
  # development only and never replaces the Linux delivery binaries.
  if [ "$build_target_os" = darwin ]; then
    build_cgo=1
  fi
fi
mkdir -p "$output_dir"
build_dir=$(mktemp -d "$output_dir/.build.XXXXXX")
trap 'rm -rf "$build_dir"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
# Explicit service entrypoints only: cmd/... would also ship development tools such as migrategen.
CGO_ENABLED="$build_cgo" GOOS="$build_target_os" GOARCH="$build_target_arch" go -C "$repo_dir/backend" build -tags="$master_build_tags" -trimpath -ldflags="-s -w -X cdn-go/pkg/licenseclient.VerificationKey=$license_verify_key$version_flag" -o "$build_dir/cdn-master" ./app/admin/service/cmd/server
CGO_ENABLED="$build_cgo" GOOS="$build_target_os" GOARCH="$build_target_arch" go -C "$repo_dir/backend" build -tags=production -trimpath -ldflags="-s -w$version_flag" -o "$build_dir/cdn-license" ./app/license/service/cmd/server
CGO_ENABLED=0 GOOS="$build_target_os" GOARCH="$build_target_arch" go -C "$repo_dir/agent" build -tags="$master_build_tags" -trimpath -ldflags="-s -w$version_flag" -o "$build_dir/cdn-agent" ./cmd/cdn-agent
CGO_ENABLED=0 GOOS="$build_target_os" GOARCH="$build_target_arch" go -C "$repo_dir/monitor" build -tags="$master_build_tags" -trimpath -ldflags="-s -w$version_flag" -o "$build_dir/cdn-monitor" ./cmd/cdn-monitor
mv "$build_dir/cdn-master" "$output_dir/cdn-master"
mv "$build_dir/cdn-license" "$output_dir/cdn-license"
mv "$build_dir/cdn-agent" "$output_dir/cdn-agent"
mv "$build_dir/cdn-monitor" "$output_dir/cdn-monitor"
printf 'Built %s/cdn-master (admin + user), cdn-license, cdn-agent and cdn-monitor, target=%s/%s, with embedded production portals; Agent and monitor CGO_ENABLED=0.\n' "${output_dir#"$repo_dir/"}" "$build_target_os" "$build_target_arch"
