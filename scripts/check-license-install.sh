#!/bin/sh
# M1-09: isolated contracts only; never install packages or contact a server.
set -eu
repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
if [ "$#" -ne 1 ] || [ "$1" != --fixtures ]; then
  printf 'Usage: %s --fixtures\n' "$0" >&2
  exit 2
fi
sh -n "$repo_dir/deploy/license/install-license.sh"
sh -n "$repo_dir/scripts/check-license-install.sh"
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s "$repo_dir/deploy/license/tests" -v
printf 'M1-09 fixtures: passed. 六系统真实 systemd VM 安装：未运行，M9 发行门禁。\n'
