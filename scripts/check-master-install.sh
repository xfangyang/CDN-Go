#!/bin/sh
# M9-01: installer contracts only; never install packages or contact a server.
set -eu
repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
if [ "$#" -ne 1 ] || [ "$1" != --fixtures ]; then
  printf 'Usage: %s --fixtures\n' "$0" >&2
  exit 2
fi
bash -n "$repo_dir/deploy/master/install-master.sh"
sh -n "$repo_dir/scripts/check-master-install.sh"
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s "$repo_dir/deploy/master/tests" -v
printf 'M9-01 fixtures: passed. 干净虚拟机真实安装：未运行，见 docs/plans/M9.md 第 8 步。\n'
