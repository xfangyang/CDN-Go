#!/bin/sh
# build the node runtime package with the slice module, then run the slice test against it
set -eu
export HOME=/root
. /etc/profile.d/cdn-go.sh
cd /opt/cdn-go-src && git pull -q && git log --oneline -1
df -h / | tail -1
start=$(date +%s); rc=0
timeout 90m python3 edge/build/runtime.py > /root/runtime-build.log 2>&1 || rc=$?
echo "build rc=$rc minutes=$(( ($(date +%s) - start) / 60 ))"
[ $rc -eq 0 ] || { tail -25 /root/runtime-build.log | sed -E 's/[A-Za-z0-9_+=-]{40,}/<masked>/g'; exit $rc; }
package=$(ls "$PWD"/dist/edge/cdn-openresty-*-cdn.2-linux-amd64.tar.gz)
echo "package $(basename "$package") $(stat -c %s "$package") bytes"
echo "sha256 $(sha256sum "$package" | cut -c1-32) $(sha256sum "$package" | cut -c33-64)"
echo "input $(grep input_sha256 dist/edge/cache.json | cut -d'"' -f4 | sed -E 's/(.{32})/\1 /')"

# the same end-to-end slice test as on the development machine, run as an unprivileged user
work=/var/tmp/cdn-slice-check
rm -rf "$work"; mkdir -p "$work/tmp"
tar -xzf "$package" -C "$work"
echo "slice module: $("$work/cdn-openresty/nginx/sbin/nginx" -V 2>&1 | grep -c -- --with-http_slice_module)"
go -C agent test -c -o "$work/slice.test" ./internal/render/
chown -R nobody "$work/tmp"; chmod -R a+rX "$work/cdn-openresty"; chmod 755 "$work" "$work/slice.test"
rc=0
(cd "$work/tmp" && setpriv --reuid=65534 --regid=65534 --clear-groups env TMPDIR="$work/tmp" CDN_SLICE_NGINX="$work/cdn-openresty/nginx/sbin/nginx" "$work/slice.test" -test.run TestSliceRealOpenResty -test.v) > "$work/test.log" 2>&1 || rc=$?
grep -E "^(=== RUN|--- |    --- |PASS|FAIL|ok)|slice_runtime_test" "$work/test.log" | cut -c1-300 | head -20
rm -rf "$work"
[ $rc -eq 0 ] || exit $rc
echo RUNTIME_READY
