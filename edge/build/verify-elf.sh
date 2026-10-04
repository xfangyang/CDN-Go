#!/bin/sh
# M0-09: every ELF must be amd64 with at most the host glibc baseline.
set -eu
root=${1:?runtime directory required}
find "$root" -type f -print | while IFS= read -r file; do
  if ! readelf -h "$file" >/dev/null 2>&1; then continue; fi
  readelf -h "$file" | grep -q 'Advanced Micro Devices X86-64'
  if readelf -d "$file" | grep -E '(RPATH|RUNPATH)' | grep -v '\$ORIGIN'; then
    printf 'Unexpected absolute runtime search path: %s\n' "$file" >&2
    exit 1
  fi
  readelf --version-info "$file" | sed -n 's/.*Name: GLIBC_\([0-9.]*\).*/\1/p' |
    awk -F. '$1 > 2 || ($1 == 2 && $2 > 28) { print "glibc too new: " $0; bad=1 } END { exit bad }'
  readelf -d "$file" | sed -n 's/.*Shared library: \[\(.*\)\].*/\1/p' |
    while IFS= read -r dep; do
      case "$dep" in
        libc.so.6|libm.so.6|libpthread.so.0|libdl.so.2|librt.so.1|ld-linux-x86-64.so.2) ;;
        *) printf 'Unexpected external dependency: %s -> %s\n' "$file" "$dep" >&2; exit 1 ;;
      esac
    done
  printf 'ELF OK %s\n' "$file"
done
