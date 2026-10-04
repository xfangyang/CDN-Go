#!/bin/sh
# M0-11A: only parsing/static validation; no preparation, networking or benchmark.
set -eu
bench_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
for script in "$bench_dir"/*.sh; do
  sh -n "$script"
done
python3 "$bench_dir/check-static.py"
luajit=${CDN_BENCH_LUAJIT:-"$bench_dir/../.work/tools/bin/luajit"}
if [ ! -x "$luajit" ]; then
  printf '固定 LuaJIT 不存在；先准备 M0-09 Lua 工具，不能跳过语法检查。\n' >&2
  exit 1
fi
for source in "$bench_dir"/*.lua; do
  CDN_BENCH_LUA_SOURCE="$source" "$luajit" -e 'assert(loadfile(os.getenv("CDN_BENCH_LUA_SOURCE")))'
done
printf 'M0-11A: Shell/Python/Lua 与配置模板静态检查通过；真实压测未运行。\n'
