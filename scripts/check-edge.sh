#!/bin/sh
# M0-09: native Lua checks only; a missing Linux runtime is never reported as passed.
set -eu
repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$repo_dir"
if [ "${1:-}" = --if-changed ] && [ -n "${CDN_EDGE_BASE_REF:-}" ]; then
  if git diff --quiet "$CDN_EDGE_BASE_REF" HEAD -- edge/; then
    printf 'Lua: edge/ 无改动，本次不运行。\n'
    exit 0
  fi
fi
python3 - "${1:-}" <<'PY'
import hashlib
import os
from pathlib import Path
import subprocess
import sys

edge = Path('edge')
files = sorted(path for path in edge.rglob('*') if path.is_file()
               and '.work' not in path.parts and '__pycache__' not in path.parts)
files.extend(Path(name) for name in ('scripts/check-edge.sh', 'scripts/install-edge-tools.py'))
digest = hashlib.sha256()
for path in files:
    digest.update(str(path).encode() + b'\0' + path.read_bytes() + b'\0')
fingerprint = digest.hexdigest()
marker = edge / '.work/lua-check.sha256'
if sys.argv[1] == '--if-changed' and marker.exists() and marker.read_text().strip() == fingerprint:
    print('Lua: edge/ 输入未变，复用已通过的语法、luacheck、busted 结果。')
    sys.exit(0)
subprocess.run(['python3', 'scripts/install-edge-tools.py'], check=True)
subprocess.run(['sh', 'edge/bench/check-syntax.sh'], check=True)
subprocess.run(['python3', '-m', 'unittest', 'discover', '-s', 'edge/test/python', '-v'], check=True)
for path in files:
    if path.suffix == '.lua':
        env = os.environ.copy()
        env['CDN_LUA_SOURCE'] = str(path)
        subprocess.run([str(edge / '.work/tools/bin/luajit'), '-e',
                        'assert(loadfile(os.getenv("CDN_LUA_SOURCE")))'], env=env, check=True)
subprocess.run([str((edge / '.work/tools/bin/luacheck').resolve()), 'lua', 'test/unit', 'bench'], cwd=edge, check=True)
env = os.environ.copy()
env['LUA_PATH'] = './lua/?.lua;./lua/?/init.lua;;'
subprocess.run([str((edge / '.work/tools/bin/busted').resolve()), 'test/unit'], cwd=edge, env=env, check=True)
marker.write_text(fingerprint + '\n')
print('Lua syntax + luacheck + nginx-independent busted: PASS')
PY
