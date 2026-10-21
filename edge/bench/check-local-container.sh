#!/bin/sh
# M0-11B: fixture addresses/workers are for nginx -t only, never deployment defaults.
set -eu
test "$(uname -m)" = x86_64
cd /kit
sha256sum -c SHA256SUMS > /evidence/sha256-check.txt
mkdir /validation/edge /validation/origin
tar -xzf /kit/runtime/cdn-openresty-*-linux-amd64.tar.gz -C /validation
normal=/validation/cdn-openresty/nginx/sbin/nginx
cp /kit/edge/bench/js-challenge.lua /validation/edge/
for scenario in baseline-no-lua baseline-js origin; do
  role=edge
  if [ "$scenario" = origin ]; then role=origin; fi
  sed -e "s|@OUTPUT@|/validation/$role|g" \
    -e 's|@RUNTIME@|/validation/cdn-openresty|g' \
    -e 's|@LISTEN_IP@|127.0.0.1|g' -e 's|@LISTEN_PORT@|18080|g' \
    -e 's|@COUNTER_CLIENT_IP@|127.0.0.1|g' \
    -e 's|@CC_WORKERS@|1|g' -e 's|@CC_AFFINITY@|0000000000000001|g' \
    "/kit/edge/bench/conf/$scenario.conf.in" > "/evidence/$scenario.conf"
  if grep -E '@[A-Z_]+@' "/evidence/$scenario.conf"; then
    printf 'Unresolved fixture placeholder.\n' >&2
    exit 1
  fi
  binary=$normal
  if [ "$scenario" = baseline-no-lua ]; then binary=/kit/no-lua/nginx-no-lua; fi
  "$binary" -e stderr -p "/validation/$role/" -c "/evidence/$scenario.conf" -t \
    > "/evidence/$scenario-test.txt" 2>&1
done
"$normal" -V > /evidence/normal-version.txt 2>&1
/kit/no-lua/nginx-no-lua -V > /evidence/no-lua-version.txt 2>&1
status=0
/kit/wrk/wrk --version > /evidence/wrk-version.txt 2>&1 || status=$?
test "$status" -eq 1
grep -E '^wrk 4\.1\.0 \[epoll\]' /evidence/wrk-version.txt
for candidate in /kit/no-lua/nginx-no-lua /kit/wrk/wrk "$normal"; do
  ldd "$candidate"
done > /evidence/ldd.txt
if grep 'not found' /evidence/ldd.txt; then exit 1; fi
if grep 'bytecode-mmap32' /evidence/ldd.txt /kit/wrk/dynamic.txt; then
  printf 'Build-only helper must not be linked into the delivery binary.\n' >&2
  exit 1
fi
# nginx -t may create an empty PID file while checking write permissions.
if [ -s /validation/edge/nginx.pid ] || [ -s /validation/origin/nginx.pid ]; then
  printf 'Unexpected nonempty server pid file.\n' >&2
  exit 1
fi
for path in /validation/edge/nginx.pid /validation/origin/nginx.pid; do
  if [ -f "$path" ]; then wc -c "$path"; fi
done > /evidence/pid-files.txt
printf 'Ubuntu 24.04 amd64: normal/no-Lua/JS/origin configuration and wrk version/link checks passed.\n'
printf 'No server startup or HTTP requests. CPU/worker fixture values are not approved CC parameters.\n'
