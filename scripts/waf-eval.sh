#!/bin/sh
# M7-11 / §10.8: measure the WAF on the sample corpus (edge/test/waf-corpus): detection rate per
# module and false positives on ordinary traffic. libinjection is built from the pinned source
# archive (checksum verified) into edge/.work, then the real library is called through the same
# FFI binding the node uses. Exits non-zero when a target or the committed baseline is missed.
set -eu
repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$repo_dir"
work=edge/.work/waf-eval
library=$work/libinjection.so.4
mkdir -p "$work"
if [ ! -f "$library" ]; then
  python3 - "$work" <<'PY'
import json
from pathlib import Path
import sys
sys.path.insert(0, "edge/build")
from fetch import fetch
work = Path(sys.argv[1])
deps = json.loads(Path("edge/deps.lock.json").read_text())
item = next(i for group in deps.values() if isinstance(group, list) for i in group
            if isinstance(i, dict) and i.get("name") == "libinjection")
cache = Path("edge/.work/sources")
cache.mkdir(parents=True, exist_ok=True)
# The archive is the one the runtime build uses; a cached copy is checked against the pinned checksum.
archive = fetch(item, cache)
print(archive)
(work / "archive").write_text(str(archive))
PY
  archive=$(cat "$work/archive")
  rm -rf "$work/src"
  mkdir -p "$work/src"
  tar -xzf "$archive" -C "$work/src" --strip-components=1
  ${CC:-cc} -O2 -fPIC -shared -Wl,-soname,libinjection.so.4 \
    "$work/src/src/libinjection_sqli.c" "$work/src/src/libinjection_xss.c" "$work/src/src/libinjection_html5.c" \
    -o "$library"
fi
luajit=${LUAJIT:-edge/.work/tools/bin/luajit}
if [ ! -x "$luajit" ]; then
  luajit=$(command -v luajit || true)
fi
if [ -z "$luajit" ]; then
  python3 scripts/install-edge-tools.py
  luajit=edge/.work/tools/bin/luajit
fi
cd edge
LUA_PATH="./lua/?.lua;./lua/?/init.lua;${LUA_PATH:-;}" exec "$luajit" test/waf-corpus/eval.lua --library "$PWD/.work/waf-eval/libinjection.so.4" "$@"
