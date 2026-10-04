#!/usr/bin/env bash
# M0-12: use the fixed project toolchain; no host-wide latest installers.
set -euo pipefail
root=$(CDPATH= cd -- "$(dirname -- "$0")/../../.." && pwd)
exec make -C "$root" tools
