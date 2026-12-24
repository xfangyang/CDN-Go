#!/bin/sh
# M0-09: this script runs inside the pinned glibc 2.28 amd64 builder only.
set -eu
test "$(uname -m)" = x86_64
test "$(getconf GNU_LIBC_VERSION)" = 'glibc 2.28'
cd /build
python3 build/fetch.py --verify-signatures --directory /sources
export SOURCE_DATE_EPOCH
SOURCE_DATE_EPOCH=$(python3 -c 'import json; print(json.load(open("deps.lock.json"))["source_date_epoch"])')
mkdir -p work /opt/cdn-openresty/lib /opt/cdn-edge-test
cd work
python3 -c 'import json, subprocess; [subprocess.run(["tar", "-xzf", "/sources/" + item["file"]], check=True) for item in json.load(open("/build/deps.lock.json"))["sources"]]'
patch --batch --fuzz=0 -d openssl-3.5.9 -p1 < /build/build/patches/openssl-clienthello-raw.patch
patch --batch --fuzz=0 -d openresty-1.31.1.1 -p1 < /build/build/patches/openresty-clienthello-ffi.patch
patch --batch --fuzz=0 -d openresty-1.31.1.1 -p1 < /build/build/patches/openresty-static-luajit.patch
patch --batch --fuzz=0 -d zlib-1.3.2 -p1 < /build/build/patches/zlib-recursive-make.patch

# Static LuaJIT avoids host library lookup and permits relocating the complete package.
make -C openresty-1.31.1.1/bundle/LuaJIT-2.1-20260415 -j2 BUILDMODE=static \
  XCFLAGS='-DLUAJIT_ENABLE_LUA52COMPAT -ffile-prefix-map=/build=.'
make -C openresty-1.31.1.1/bundle/LuaJIT-2.1-20260415 install BUILDMODE=static \
  PREFIX=/opt/cdn-openresty/luajit
cd openresty-1.31.1.1
./configure --prefix=/opt/cdn-openresty --with-luajit=/opt/cdn-openresty/luajit \
  --with-openssl=/build/work/openssl-3.5.9 --with-openssl-opt='no-shared no-tests no-module' \
  --with-pcre=/build/work/pcre2-10.49 --with-pcre-jit --with-zlib=/build/work/zlib-1.3.2 \
  --with-http_ssl_module --with-http_v2_module --with-http_v3_module --with-http_slice_module --with-stream_ssl_module \
  --with-stream_ssl_preread_module --with-threads \
  --without-http_auth_basic_module \
  --with-cc-opt='-O2 -march=x86-64 -mtune=generic -ffile-prefix-map=/build=.' \
  --with-ld-opt='-Wl,-z,relro,-z,now'
make -j2
make install
ln -sfn ../nginx/sbin/nginx /opt/cdn-openresty/bin/openresty
cd /build/work/libinjection-4.0.0
gcc -O2 -march=x86-64 -mtune=generic -fPIC -shared -fstack-protector-strong \
  -Wl,-z,relro,-z,now -Wl,-soname,libinjection.so.4 -ffile-prefix-map=/build=. \
  src/libinjection_sqli.c src/libinjection_xss.c src/libinjection_html5.c \
  -o /opt/cdn-openresty/lib/libinjection.so.4
gcc -O2 -I src /build/test/tools/injection-oracle.c \
  src/libinjection_sqli.c src/libinjection_xss.c src/libinjection_html5.c \
  -o /opt/cdn-edge-test/injection-oracle
rpm -qa --qf '%{NAME}-%{EPOCHNUM}:%{VERSION}-%{RELEASE}.%{ARCH}\n' | sort > /opt/cdn-openresty/build-rpms.txt
/opt/cdn-openresty/nginx/sbin/nginx -V 2> /opt/cdn-openresty/nginx-build.txt
