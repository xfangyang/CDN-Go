#!/bin/sh
# S8 TEST ONLY: tool chain for a fresh Ubuntu 24.04 x86_64 master, then the edge runtime.
# Usage: sh scripts/s8/setup-host.sh   (as root, from a checkout of this repository)
# Versions come from docs/versions.lock.json; Go and Node.js are checked against
# the digests their official sites publish.
set -eu
[ "$(id -u)" -eq 0 ] || { echo "run as root" >&2; exit 1; }
repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
export DEBIAN_FRONTEND=noninteractive

# Compiling on an 8 GB host leaves little headroom: add swap when there is none.
if [ "$(awk '/^MemTotal/ {print $2}' /proc/meminfo)" -lt 12000000 ] && [ -z "$(swapon --noheadings --show)" ]; then
  echo "== 4 GB swap"
  fallocate -l 4G /swapfile && chmod 600 /swapfile && mkswap /swapfile >/dev/null && swapon /swapfile
  grep -q '^/swapfile ' /etc/fstab || echo '/swapfile none swap sw 0 0' >> /etc/fstab
fi

echo "== system packages"
# A fresh host runs unattended upgrades right after boot: wait for the package lock.
apt-get update -qq
apt-get -o DPkg::Lock::Timeout=1200 install -y -qq docker.io docker-buildx git python3 build-essential certbot curl xz-utils openssl >/dev/null
systemctl enable --now docker >/dev/null 2>&1

version() {
  python3 -c 'import json,sys
def find(node, key):
    if isinstance(node, dict):
        if isinstance(node.get(key), str): return node[key]
        for value in node.values():
            found = find(value, key)
            if found: return found
print(find(json.load(open(sys.argv[1])), sys.argv[2]) or sys.exit("no version for " + sys.argv[2]))' \
    "$repo_dir/docs/versions.lock.json" "$1"
}
go_version=$(version go)
node_version=$(version node)
pnpm_version=$(version pnpm)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

verify() { # file expected-sha256
  [ -n "$2" ] && [ "$(sha256sum "$1" | cut -d ' ' -f1)" = "$2" ] || { echo "digest mismatch: $1" >&2; exit 1; }
}

if [ "$(/usr/local/go/bin/go env GOVERSION 2>/dev/null)" != "go$go_version" ]; then
  echo "== Go $go_version"
  name=go$go_version.linux-amd64.tar.gz
  curl -fsSL --proto '=https' -o "$tmp/$name" "https://go.dev/dl/$name"
  expected=$(curl -fsSL --proto '=https' 'https://go.dev/dl/?mode=json&include=all' | python3 -c 'import json,sys
print(next(f["sha256"] for r in json.load(sys.stdin) for f in r["files"] if f["filename"] == sys.argv[1]))' "$name")
  verify "$tmp/$name" "$expected"
  rm -rf /usr/local/go
  tar -C /usr/local -xzf "$tmp/$name"
fi

if [ "$(/opt/node/bin/node -v 2>/dev/null)" != "v$node_version" ]; then
  echo "== Node.js $node_version"
  name=node-v$node_version-linux-x64.tar.xz
  base=https://nodejs.org/dist/v$node_version
  curl -fsSL --proto '=https' -o "$tmp/$name" "$base/$name"
  verify "$tmp/$name" "$(curl -fsSL --proto '=https' "$base/SHASUMS256.txt" | awk -v n="$name" '$2 == n {print $1}')"
  rm -rf /opt/node && mkdir -p /opt/node
  tar -C /opt/node --strip-components=1 -xJf "$tmp/$name"
fi

printf 'export PATH=/usr/local/go/bin:/opt/node/bin:/root/go/bin:$PATH\n' > /etc/profile.d/cdn-go.sh
. /etc/profile.d/cdn-go.sh
[ "$(pnpm -v 2>/dev/null)" = "$pnpm_version" ] || npm install -g --silent "pnpm@$pnpm_version" --registry=https://registry.npmjs.org/

echo "== edge runtime (OpenResty package; takes a while)"
(cd "$repo_dir" && python3 edge/build/runtime.py)
ls "$repo_dir"/dist/edge/cdn-openresty-*-linux-amd64.tar.gz
echo "host ready"
