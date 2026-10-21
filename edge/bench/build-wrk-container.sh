#!/bin/sh
# M0-11A: deferred build; only M0-11B approval permits execution.
set -eu
test "$(uname -m)" = x86_64
test "$(getconf GNU_LIBC_VERSION)" = 'glibc 2.28'
mkdir /build/wrk-bench
cd /build/wrk-bench
python3 - <<'PY'
import hashlib
import json
import tarfile

lock = json.load(open('/bench/versions.lock'))['wrk']
with open('/wrk.tar.gz', 'rb') as source:
    if hashlib.sha256(source.read()).hexdigest() != lock['sha256']:
        raise SystemExit('wrk archive SHA256 mismatch; stopped')
with tarfile.open('/wrk.tar.gz') as archive:
    for item in lock['dependencies']:
        data = archive.extractfile('wrk-4.1.0/' + item['file']).read()
        if hashlib.sha256(data).hexdigest() != item['sha256']:
            raise SystemExit('wrk bundled dependency SHA256 mismatch; stopped')
    # Extraction is allowed only after the complete fixed archive has been verified.
    archive.extractall('.')
PY
cd wrk-4.1.0
# Build the unchanged target dependencies first. The helper only corrects the
# build VM's MAP_32BIT handling while this same LuaJIT emits bytecode.o.
make -j2 VER=4.1.0 obj/lib/libluajit-5.1.a obj/lib/libssl.a
gcc -O2 -Wall -Wextra -Werror -fPIC -shared /bench/bytecode-mmap32.c -ldl -o /build/bytecode-mmap32.so
LD_PRELOAD=/build/bytecode-mmap32.so obj/bin/luajit -b "$PWD/src/wrk.lua" "$PWD/obj/bytecode.o"
make -j2 VER=4.1.0
# wrk 4.1.0 prints the version, then exits 1 because no target URL is given.
# Supplying a URL to get exit 0 would start traffic and is forbidden in a build step.
version_status=0
./wrk --version > /out/wrk-version.txt 2>&1 || version_status=$?
test "$version_status" -eq 1
grep -E '^wrk 4\.1\.0 \[epoll\]' /out/wrk-version.txt
cp wrk LICENSE NOTICE /out/
cp obj/LuaJIT-2.1.0-beta3/COPYRIGHT /out/LuaJIT-COPYRIGHT
cp obj/openssl-1.1.0g/LICENSE /out/OpenSSL-LICENSE
cp /bench/versions.lock /out/
cp /bench/bytecode-mmap32.c /out/
printf '%s\n' 'Build only: LD_PRELOAD=/build/bytecode-mmap32.so obj/bin/luajit -b src/wrk.lua obj/bytecode.o' \
  'No wrk/LuaJIT target source, target compile flags or target library versions changed.' \
  'The helper is not linked or preloaded when executing the delivered wrk.' > /out/bytecode-build.txt
rpm -qa --qf '%{NAME}-%{EPOCHNUM}:%{VERSION}-%{RELEASE}.%{ARCH}\n' | sort > /out/build-rpms.txt
readelf -d wrk > /out/dynamic.txt
cd /out
sha256sum wrk wrk-version.txt versions.lock LICENSE NOTICE LuaJIT-COPYRIGHT OpenSSL-LICENSE build-rpms.txt dynamic.txt bytecode-mmap32.c bytecode-build.txt > SHA256SUMS
printf 'wrk candidate built; no benchmark has run.\n'
