#!/bin/sh
# Install the pinned official release; verify the archive and installed executable.
set -eu

version=2.14.0
repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
install_dir=${1:-"$repo_dir/bin"}
. "$repo_dir/scripts/tool-cache.sh"
if [ "$#" -gt 1 ]; then
  printf 'Usage: %s [install-directory]\n' "$0" >&2
  exit 2
fi

case "$(uname -s)" in
  Darwin) platform=darwin ;;
  Linux) platform=linux ;;
  *) printf 'Unsupported operating system\n' >&2; exit 1 ;;
esac
case "$(uname -m)" in
  x86_64|amd64) platform=$platform-amd64 ;;
  arm64|aarch64) platform=$platform-arm64 ;;
  *) printf 'Unsupported architecture\n' >&2; exit 1 ;;
esac

# SHA256 values from the official v2.14.0 release checksums.
case "$platform" in
  darwin-amd64) expected=a5667c1c3536be1740133213e1e822bfb8f0d98ea12903174d6d5f635e4ed68d ;;
  darwin-arm64) expected=5ef5f36a7147e91dc58ef9ef4d11bb7bad5ead0c76eb6c01327a73c641d1dcc3 ;;
  linux-amd64) expected=ab90aeb7b066f92a33415b638a50fe5344bbb75a0d32ad30cc248d88f81032ab ;;
  linux-arm64) expected=ee7ec5f3453d15ddf106fae5a4d6c71737712348a979d1fe9cd52ec7ea299bae ;;
esac

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    printf 'sha256sum or shasum is required\n' >&2
    return 1
  fi
}

binary=$install_dir/golangci-lint
identity=$version-$platform-$expected
if cached_binary "$binary" "$identity"; then
  installed_version=$("$binary" version)
  case "$installed_version" in
    "golangci-lint has version $version "*) printf '%s (verified installation; skipping)\n' "$installed_version"; exit 0 ;;
  esac
fi

mkdir -p "$install_dir/.cache"
temp_dir=$(mktemp -d "$install_dir/.golangci-lint.XXXXXX")
trap 'rm -rf "$temp_dir"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

archive_name=golangci-lint-$version-$platform.tar.gz
archive=$install_dir/.cache/$archive_name
if [ ! -f "$archive" ] || [ "$(sha256 "$archive")" != "$expected" ]; then
  curl --fail --show-error --silent --location --proto '=https' --proto-redir '=https' --tlsv1.2 \
    --connect-timeout 20 --max-time 240 --retry 3 \
    "https://github.com/golangci/golangci-lint/releases/download/v$version/$archive_name" \
    --output "$temp_dir/$archive_name"
  if [ "$(sha256 "$temp_dir/$archive_name")" != "$expected" ]; then
    printf 'golangci-lint archive SHA256 verification failed\n' >&2
    exit 1
  fi
  mv -f "$temp_dir/$archive_name" "$archive"
fi

# Establish or repair the local stamp from the checksum-verified official release.
member=golangci-lint-$version-$platform/golangci-lint
tar -xzf "$archive" -C "$temp_dir" "$member"
binary=$install_dir/golangci-lint
if [ ! -x "$binary" ] || ! cmp -s "$temp_dir/$member" "$binary"; then
  install -m 755 "$temp_dir/$member" "$temp_dir/golangci-lint"
  mv -f "$temp_dir/golangci-lint" "$binary"
fi
installed_version=$("$binary" version)
case "$installed_version" in
  "golangci-lint has version $version "*) printf '%s\n' "$installed_version" ;;
  *) printf 'golangci-lint version verification failed\n' >&2; exit 1 ;;
esac

stamp_binary "$binary" "$identity"
