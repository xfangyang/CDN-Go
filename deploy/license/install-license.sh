#!/bin/sh
# M1-09: native installation only; the adjacent audited helper is part of this installer.
set -eu
umask 077
installer_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
exec python3 "$installer_dir/install.py" "$@"
