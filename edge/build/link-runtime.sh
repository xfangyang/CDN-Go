#!/bin/sh
# M0-09: final linkage is separate from compilation, then audited before packaging.
set -eu
export SOURCE_DATE_EPOCH
SOURCE_DATE_EPOCH=$(python3 -c 'import json; print(json.load(open("/build/deps.lock.json"))["source_date_epoch"])')
luajit=/build/work/openresty-1.31.1.1/bundle/LuaJIT-2.1-20260415
rm "$luajit/src/luajit"
make -C "$luajit/src" BUILDMODE=static \
  XCFLAGS='-DLUAJIT_ENABLE_LUA52COMPAT -ffile-prefix-map=/build=.' \
  TARGET_LDFLAGS=-static-libgcc luajit
make -C "$luajit" install BUILDMODE=static PREFIX=/opt/cdn-openresty/luajit
cd /build/work/openresty-1.31.1.1/build/nginx-1.31.1
rm objs/nginx
make -f objs/Makefile LINK='cc -static-libgcc' objs/nginx
install -m 0755 objs/nginx /opt/cdn-openresty/nginx/sbin/nginx
printf '%s\n' 'NGINX final LINK=cc -static-libgcc' 'LuaJIT final TARGET_LDFLAGS=-static-libgcc' \
  > /opt/cdn-openresty/final-link.txt
