#!/usr/bin/env python3
"""M0-09: deterministic ar headers without changing object bytes or member order."""
from pathlib import Path
import subprocess
import tempfile


def normalize(path):
    path = path.resolve()
    members = subprocess.check_output(["ar", "t", str(path)]).decode().splitlines()
    if not members or len(set(members)) != len(members) or any(Path(name).name != name for name in members):
        raise RuntimeError("Unexpected static archive members: " + str(path))
    with tempfile.TemporaryDirectory(prefix="cdn-ar-") as directory:
        subprocess.run(["ar", "x", str(path)], cwd=directory, check=True)
        rebuilt = Path(directory) / "normalized.a"
        subprocess.run(["ar", "rcsD", str(rebuilt)] + members, cwd=directory, check=True)
        path.write_bytes(rebuilt.read_bytes())


if __name__ == "__main__":
    normalize(Path("/opt/cdn-openresty/luajit/lib/libluajit-5.1.a"))
