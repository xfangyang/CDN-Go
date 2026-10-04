#!/bin/sh
# M0-11A: same verified sources/compiler/flags as M0-09; only Lua module selection differs.
set -eu
test "$(uname -m)" = x86_64
test "$(getconf GNU_LIBC_VERSION)" = 'glibc 2.28'
cd /build
python3 build/fetch.py --verify-signatures --directory /sources
export SOURCE_DATE_EPOCH
SOURCE_DATE_EPOCH=$(python3 -c 'import json; print(json.load(open("deps.lock.json"))["source_date_epoch"])')
mkdir /build/nolua
cd /build/nolua
for archive in openresty-1.31.1.1 openssl-3.5.9 pcre2-10.49 zlib-1.3.2; do
  tar -xzf "/sources/$archive.tar.gz"
done
patch --batch --fuzz=0 -d openssl-3.5.9 -p1 < /build/build/patches/openssl-clienthello-raw.patch
patch --batch --fuzz=0 -d openresty-1.31.1.1 -p1 < /build/build/patches/openresty-clienthello-ffi.patch
patch --batch --fuzz=0 -d openresty-1.31.1.1 -p1 < /build/build/patches/openresty-static-luajit.patch
patch --batch --fuzz=0 -d zlib-1.3.2 -p1 < /build/build/patches/zlib-recursive-make.patch
cd openresty-1.31.1.1
./configure --prefix=/opt/cdn-no-lua --without-http_lua_module --without-http_lua_upstream_module --without-stream_lua_module \
  --with-openssl=/build/nolua/openssl-3.5.9 --with-openssl-opt='no-shared no-tests no-module' \
  --with-pcre=/build/nolua/pcre2-10.49 --with-pcre-jit --with-zlib=/build/nolua/zlib-1.3.2 \
  --with-http_ssl_module --with-http_v2_module --with-stream --with-stream_ssl_module \
  --with-stream_ssl_preread_module --with-threads --without-http_auth_basic_module \
  --with-cc-opt='-O2 -march=x86-64 -mtune=generic -ffile-prefix-map=/build=.' \
  --with-ld-opt='-Wl,-z,relro,-z,now'
make -j2
make install
binary=/opt/cdn-no-lua/nginx/sbin/nginx
"$binary" -V 2> /out/nginx-build.txt
readelf -d "$binary" > /out/dynamic.txt
nm "$binary" > /out/symbols.txt
if grep -E 'ngx_(http|stream)_lua|luaL?_|luajit|liblua' /out/symbols.txt /out/dynamic.txt; then
  printf 'Lua symbol or library found; no-Lua baseline rejected.\n' >&2
  exit 1
fi
if grep -E -- '--add(-dynamic)?-module=[^ ]*(ngx_lua|ngx_stream_lua)' /out/nginx-build.txt; then
  printf 'Lua module found in configure arguments.\n' >&2
  exit 1
fi
cp "$binary" /out/nginx-no-lua
cp /build/deps.lock.json /out/
# Retain the upstream notice bundle; the symbol/module records identify the subset linked here.
cp -R /opt/cdn-openresty/licenses /out/licenses
rpm -qa --qf '%{NAME}-%{EPOCHNUM}:%{VERSION}-%{RELEASE}.%{ARCH}\n' | sort > /out/build-rpms.txt
cd /out
sha256sum nginx-no-lua nginx-build.txt dynamic.txt symbols.txt deps.lock.json build-rpms.txt > SHA256SUMS
find licenses -type f -print0 | sort -z | xargs -0 sha256sum >> SHA256SUMS
printf 'No-Lua candidate built; runtime and performance validation still required on the approved node.\n'
