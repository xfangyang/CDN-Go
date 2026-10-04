#!/usr/bin/env python3
"""M0-09: input-hash cache for the amd64 runtime; no cache hit without artifact verification."""
import argparse
import hashlib
import json
from pathlib import Path
import subprocess
import sys

from fetch import digest, fetch

if sys.version_info < (3, 10):
    sys.exit("Host build orchestration requires Python 3.10 or newer.")

EDGE = Path(__file__).resolve().parents[1]
REPO = EDGE.parent
OUTPUT = REPO / "dist/edge"


def input_hash():
    paths = []
    for name in ("build", "lua", "licenses", "test/tools"):
        paths.extend(path for path in (EDGE / name).rglob("*")
                     if path.is_file() and "__pycache__" not in path.parts)
    paths.extend(EDGE / name for name in ("VERSION", "deps.lock.json", "images.lock.json",
                                         "bundled-components.lock.json", ".dockerignore"))
    value = hashlib.sha256()
    for path in sorted(paths):
        value.update(str(path.relative_to(EDGE)).encode() + b"\0" + path.read_bytes() + b"\0")
    return value.hexdigest()


def cache_matches(fingerprint):
    try:
        record = json.loads((OUTPUT / "cache.json").read_text())
        if record["input_sha256"] != fingerprint:
            return False
        filename = "cdn-openresty-" + (EDGE / "VERSION").read_text().strip() + "-linux-amd64.tar.gz"
        if set(record["artifacts"]) != {filename, "tools/injection-oracle"}:
            return False
        for filename, sha in record["artifacts"].items():
            if digest(OUTPUT / filename) != sha:
                raise RuntimeError("Cached runtime SHA256 mismatch (stopped): " + filename)
        return True
    except (OSError, ValueError, KeyError):
        return False


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--cached-only", action="store_true")
    parser.add_argument("--rebuild", action="store_true")
    args = parser.parse_args()
    fingerprint = input_hash()
    if not args.rebuild and cache_matches(fingerprint):
        print("Runtime cache verified:", fingerprint)
        return
    if args.cached_only:
        print("运行包相关测试：未运行（需 make check-full）；没有匹配输入的有效缓存包。")
        sys.exit(3)
    sources = json.loads((EDGE / "deps.lock.json").read_text())["sources"]
    cache = EDGE / ".work/sources"
    cache.mkdir(parents=True, exist_ok=True)
    for source in sources:
        fetch(source, cache)
        if "signature" in source:
            fetch(source["signature"], cache)
    rpm_dir = EDGE / ".work/rpms"
    rpm_dir.mkdir(parents=True, exist_ok=True)
    for item in json.loads((EDGE / "build/rpms.lock.json").read_text())["packages"]:
        fetch(item, rpm_dir)
    image = "cdn-go-edge-build:" + fingerprint[:24]
    command = ["docker", "buildx", "build", "--platform", "linux/amd64", "--load",
               "-f", str(EDGE / "build/Dockerfile"), "-t", image]
    if args.rebuild:
        command.append("--no-cache")
    subprocess.run(command + [str(EDGE)], check=True)
    OUTPUT.mkdir(parents=True, exist_ok=True)
    subprocess.run(["docker", "run", "--rm", "--platform", "linux/amd64",
                    "-v", str(OUTPUT) + ":/out", image, "/out"], check=True)
    filename = "cdn-openresty-" + (EDGE / "VERSION").read_text().strip() + "-linux-amd64.tar.gz"
    record = {"input_sha256": fingerprint, "image": image,
              "artifacts": {name: digest(OUTPUT / name) for name in (filename, "tools/injection-oracle")}}
    (OUTPUT / "cache.json").write_text(json.dumps(record, indent=2) + "\n")
    print("Runtime built and recorded:", fingerprint)


if __name__ == "__main__":
    main()
