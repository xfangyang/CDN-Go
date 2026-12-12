#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
case "${1:---fixtures}" in
  --fixtures) ;;
  *) printf 'usage: scripts/check-node-install.sh --fixtures\n' >&2; exit 2 ;;
esac
python3 deploy/node/generate.py --check
sh -n deploy/node/install.sh
sh -n deploy/node/uninstall.sh
python3 -m unittest discover -s scripts/tests -p test_node_install.py -v
printf 'M3-10 local node fixtures passed; real systemd VMs and expanded release certification: not run.\n'
