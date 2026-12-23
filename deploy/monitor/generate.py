#!/usr/bin/env python3
"""Generate auditable standalone shell entries from the monitor-only source."""
import argparse
from pathlib import Path


def generate(output, uninstall=False):
    source = Path(__file__).resolve().parent
    body = (source / "install.py").read_text()
    body = body.replace("ASSETS = {}  # Filled by generate.py; source tests can read the adjacent unit.",
                        "ASSETS = " + repr({"unit": (source / "cdn-monitor.service").read_text()}))
    prefix = " --uninstall" if uninstall else ""
    shell = '''#!/bin/sh
set -eu
# Messages are Chinese: keep UTF-8 whatever the shell locale is.
export PYTHONUTF8=1
command -v python3 >/dev/null 2>&1 || { echo MONITOR_PYTHON_3_9_REQUIRED >&2; exit 1; }
python3 -c 'import sys; sys.exit(0 if sys.version_info >= (3,9) else 1)' || { echo MONITOR_PYTHON_3_9_REQUIRED >&2; exit 1; }
exec python3 -''' + prefix + ''' "$@" <<'CDN_MONITOR_PYTHON'
''' + body + "\nCDN_MONITOR_PYTHON\n"
    output.write_text(shell)
    output.chmod(0o755)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--output", type=Path)
    parser.add_argument("--uninstall", action="store_true")
    args = parser.parse_args()
    if args.output:
        generate(args.output, uninstall=args.uninstall)
    else:
        source = Path(__file__).resolve().parent
        generate(source / "install.sh")
        generate(source / "uninstall.sh", uninstall=True)
