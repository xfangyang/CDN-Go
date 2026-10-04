#!/bin/sh
# M0-02: Install the fixed generators without changing the application's modules.
set -eu

repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
install_dir=${1:-"$repo_dir/bin"}
. "$repo_dir/scripts/tool-cache.sh"
if [ "$#" -gt 1 ]; then
  printf 'Usage: %s [install-directory]\n' "$0" >&2
  exit 2
fi
for command_name in go curl unzip; do
  if ! command -v "$command_name" >/dev/null 2>&1; then
    printf 'Required command is missing: %s\n' "$command_name" >&2
    exit 1
  fi
done

mkdir -p "$install_dir"
install_dir=$(CDPATH= cd -- "$install_dir" && pwd)
temp_dir=$(mktemp -d "${TMPDIR:-/tmp}/cdn-go-generators.XXXXXX")
trap 'chmod -R u+w "$temp_dir"; rm -rf "$temp_dir"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

# Versioned go install verifies module downloads through the Go module checksum
# mechanism. Work outside backend/ so no go.mod or go.sum is rewritten.
cd "$temp_dir"
export GOBIN="$install_dir"
export GOWORK=off

# The pinned protobuf-go v1.36.11 integration tests use protobuf/protoc 33.2.
# Checksums are the official v33.2 release asset SHA256 digests:
# https://api.github.com/repos/protocolbuffers/protobuf/releases/tags/v33.2
protoc_version=33.2
case "$(uname -s)-$(uname -m)" in
  Darwin-arm64)
    protoc_platform=osx-aarch_64
    protoc_sha256=5be1427127788c9f7dd7d606c3e69843dd3587327dea993917ffcb77e7234b44
    ;;
  Darwin-x86_64)
    protoc_platform=osx-x86_64
    protoc_sha256=dba51cfcc85076d56e7de01a647865c5a7f995c3dce427d5215b53e50b7be43f
    ;;
  Linux-aarch64|Linux-arm64)
    protoc_platform=linux-aarch_64
    protoc_sha256=706662a332683aa2fffe1c4ea61588279d31679cd42d91c7d60a69651768edb8
    ;;
  Linux-x86_64)
    protoc_platform=linux-x86_64
    protoc_sha256=b24b53f87c151bfd48b112fe4c3a6e6574e5198874f38036aff41df3456b8caf
    ;;
  *)
    printf 'Unsupported protoc platform: %s-%s\n' "$(uname -s)" "$(uname -m)" >&2
    exit 1
    ;;
esac
if [ -x "$install_dir/protoc" ] && [ "$("$install_dir/protoc" --version)" = "libprotoc $protoc_version" ] && [ -f "$install_dir/include/google/protobuf/descriptor.proto" ]; then
  printf 'protoc %s already installed; skipping.\n' "$protoc_version"
else
printf 'Installing protoc %s (%s)\n' "$protoc_version" "$protoc_platform"
curl --fail --silent --show-error --location --retry 3 --connect-timeout 15 --max-time 180 \
  "https://github.com/protocolbuffers/protobuf/releases/download/v$protoc_version/protoc-$protoc_version-$protoc_platform.zip" \
  --output protoc.zip
if command -v sha256sum >/dev/null 2>&1; then
  printf '%s  protoc.zip\n' "$protoc_sha256" | sha256sum --check -
elif command -v shasum >/dev/null 2>&1; then
  printf '%s  protoc.zip\n' "$protoc_sha256" | shasum -a 256 --check -
else
  printf 'SHA256 verification requires sha256sum or shasum.\n' >&2
  exit 1
fi
unzip -q protoc.zip -d protoc
cp protoc/bin/protoc "$install_dir/protoc"
chmod 755 "$install_dir/protoc"
mkdir -p "$install_dir/include"
cp -R protoc/include/. "$install_dir/include/"
"$install_dir/protoc" --version

fi

while IFS= read -r tool; do
  [ -n "$tool" ] || continue
  package=${tool%@*}
  tool_version=${tool##*@}
  name=${package##*/}
  case "$name" in v[0-9]*) parent=${package%/*}; name=${parent##*/} ;; esac
  if installed_go_tool "$install_dir/$name" "$package" "$tool_version"; then
    printf '%s %s already installed; skipping.\n' "$name" "$tool_version"
  else
    printf 'Installing %s\n' "$tool"
    go install -trimpath "$tool"
    installed_go_tool "$install_dir/$name" "$package" "$tool_version" || exit 1
  fi
done <<'TOOLS'
github.com/tx7do/go-wind-toolkit/gowind/cmd/gow@v1.0.2-0.20260831125122-5bb4931991b2
github.com/bufbuild/buf/cmd/buf@v1.72.0
entgo.io/ent/cmd/ent@v0.14.6
google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.11
google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2
github.com/go-kratos/kratos/cmd/protoc-gen-go-http/v2@v2.0.0-20251205160234-b9fab9a5a5ab
github.com/go-kratos/kratos/cmd/protoc-gen-go-errors/v2@v2.0.0-20251205160234-b9fab9a5a5ab
github.com/envoyproxy/protoc-gen-validate@v1.3.3
github.com/tx7do/go-wind-toolkit/protoc-gen-go-redact@v0.0.0-20260831125122-5bb4931991b2
github.com/google/gnostic/cmd/protoc-gen-openapi@v0.7.1
TOOLS

# The upstream TypeScript plugin requires a sibling module via a relative
# replace. Download both modules at the same commit and preserve that layout.
typescript_version=v0.0.0-20260930120145-e3d2a3635e9c
toolkit=github.com/tx7do/go-wind-toolkit
if cached_binary "$install_dir/protoc-gen-typescript-http" "$typescript_version"; then
  printf 'TypeScript generator %s already installed; skipping.\n' "$typescript_version"
else
for module in protoc-gen-typescript-http protoc-gen-common; do
  dependency=$toolkit/$module@$typescript_version
  go mod download "$dependency"
  source_dir=$(go list -m -f '{{.Dir}}' "$dependency")
  if [ -z "$source_dir" ] || [ ! -d "$source_dir" ]; then
    printf 'Downloaded source directory is missing: %s\n' "$dependency" >&2
    exit 1
  fi
  cp -R "$source_dir" "$temp_dir/$module"
  # Module-cache directories are read-only; only the disposable copy is changed.
  chmod -R u+w "$temp_dir/$module"
done
(
  cd "$temp_dir/protoc-gen-typescript-http"
  go build -trimpath -o "$install_dir/protoc-gen-typescript-http" .
)
printf 'Installed TypeScript generator and common module at %s\n' "$typescript_version"
stamp_binary "$install_dir/protoc-gen-typescript-http" "$typescript_version"
fi
# M0-04: build the descriptor-based protojson adapter from this checkout.
# Hash source, module locks and compiler identity; a stale local adapter must rebuild.
{
  go version
  go env GOHOSTOS GOHOSTARCH
  for source in "$repo_dir/backend/tools/protoc-gen-typescript-http-json/"*.go "$repo_dir/backend/go.mod" "$repo_dir/backend/go.sum"; do
    sha256_file "$source"
  done
} > "$temp_dir/adapter-inputs"
adapter_version=$(sha256_file "$temp_dir/adapter-inputs")
if cached_binary "$install_dir/protoc-gen-typescript-http-json" "$adapter_version"; then
  printf 'TypeScript JSON adapter matches sources; skipping.\n'
else
  go -C "$repo_dir/backend" build -trimpath -o "$install_dir/protoc-gen-typescript-http-json" ./tools/protoc-gen-typescript-http-json
  stamp_binary "$install_dir/protoc-gen-typescript-http-json" "$adapter_version"
fi
printf 'Generation tools are available in %s\n' "$install_dir"
