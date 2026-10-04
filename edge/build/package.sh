#!/bin/sh
# M0-09: deterministic runtime archive; the C test oracle is a separate test artifact.
set -eu
out=${1:?output directory required}
mkdir -p "$out/tools"
version=$(cat /build/VERSION)
epoch=$(python3 -c 'import json; print(json.load(open("/build/deps.lock.json"))["source_date_epoch"])')
filename="cdn-openresty-$version-linux-amd64.tar"
tar --sort=name --mtime="@$epoch" --owner=0 --group=0 --numeric-owner \
  -C /opt -cf "$out/$filename" cdn-openresty
gzip -n -f "$out/$filename"
cp /opt/cdn-edge-test/injection-oracle "$out/tools/injection-oracle"
cd "$out"
sha256sum "$filename.gz" tools/injection-oracle > SHA256SUMS
printf 'Runtime package: %s\n' "$out/$filename.gz"
