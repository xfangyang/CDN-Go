#!/usr/bin/env python3
"""M0-11B: assemble a checked offline kit; never start services or send requests."""
import argparse
import gzip
import hashlib
import json
from pathlib import Path, PurePosixPath
import re
import shutil
import subprocess
import sys
import tarfile

HERE = Path(__file__).resolve().parent
EDGE = HERE.parent
# A copied kit must remain byte-for-byte unchanged even when verifying itself.
sys.dont_write_bytecode = True
sys.path.insert(0, str(EDGE / "build"))
import runtime


def digest(path):
    value = hashlib.sha256()
    with path.open("rb") as source:
        for chunk in iter(lambda: source.read(1024 * 1024), b""):
            value.update(chunk)
    return value.hexdigest()


def inventory(root):
    result = {}
    for path in sorted(root.rglob("*")):
        if path.is_symlink():
            raise RuntimeError("Offline kit cannot contain symlinks: " + str(path))
        if path.is_file() and path != root / "SHA256SUMS":
            result[path.relative_to(root).as_posix()] = digest(path)
    return result


def verify(root, *, exact=True):
    records = {}
    for line in (root / "SHA256SUMS").read_text().splitlines():
        match = re.fullmatch(r"([0-9a-f]{64})  (.+)", line)
        if not match:
            raise RuntimeError("Invalid SHA256SUMS record")
        name = match[2]
        path = PurePosixPath(name)
        if path.is_absolute() or ".." in path.parts or path.as_posix() != name or name in records:
            raise RuntimeError("Unsafe or duplicate checksum path: " + name)
        if root.is_symlink() or any((root.joinpath(*path.parts[:index])).is_symlink()
                                    for index in range(1, len(path.parts) + 1)):
            raise RuntimeError("Checksum path contains a symlink: " + name)
        if not (root / name).is_file() or digest(root / name) != match[1]:
            raise RuntimeError("Missing file or SHA256 mismatch: " + name)
        records[name] = match[1]
    if not records or (exact and records != inventory(root)):
        raise RuntimeError("Incomplete SHA256SUMS inventory")
    return records


def write_checksums(root):
    (root / "SHA256SUMS").write_text("".join(
        f"{sha}  {name}\n" for name, sha in inventory(root).items()))


def archive(root, epoch):
    path = root.with_name(root.name + "-linux-amd64.tar.gz")
    with path.open("xb") as raw, gzip.GzipFile(filename="", mode="wb", fileobj=raw, mtime=0) as compressed:
        with tarfile.open(mode="w", fileobj=compressed, format=tarfile.PAX_FORMAT) as bundle:
            for source in [root, *sorted(root.rglob("*"))]:
                name = "M0-11B" if source == root else "M0-11B/" + source.relative_to(root).as_posix()
                info = bundle.gettarinfo(str(source), name)
                info.uid = info.gid = 0
                info.uname = info.gname = ""
                info.mtime = epoch
                info.mode = 0o755 if source.is_dir() or source.stat().st_mode & 0o111 else 0o644
                if source.is_file():
                    with source.open("rb") as data:
                        bundle.addfile(info, data)
                else:
                    bundle.addfile(info)
    path.with_name(path.name + ".sha256").write_text(f"{digest(path)}  {path.name}\n")
    return path


def assemble(args):
    if not re.fullmatch(r"sha256:[0-9a-f]{64}", args.builder_image):
        raise RuntimeError("Use the immutable M0-09 builder ImageID")
    fingerprint = runtime.input_hash()
    if not runtime.cache_matches(fingerprint):
        raise RuntimeError("M0-09 runtime cache must match current inputs")
    cache = json.loads((runtime.OUTPUT / "cache.json").read_text())
    image = json.loads(subprocess.check_output(["docker", "image", "inspect", cache["image"]], text=True))[0]
    if (image["Id"] != args.builder_image or image["Os"] != "linux" or image["Architecture"] != "amd64"):
        raise RuntimeError("Builder does not match the verified M0-09 cache")
    for directory in (args.no_lua_dir, args.wrk_dir):
        verify(directory)
    if (args.no_lua_dir / "deps.lock.json").read_bytes() != (EDGE / "deps.lock.json").read_bytes():
        raise RuntimeError("No-Lua dependency lock differs from M0-09")
    if (args.wrk_dir / "versions.lock").read_bytes() != (HERE / "versions.lock").read_bytes():
        raise RuntimeError("wrk dependency lock differs from the approved source lock")
    helper = json.loads((HERE / "versions.lock").read_text())["wrk"]["bytecode_build"]
    if digest(args.wrk_dir / helper["helper"]) != helper["sha256"]:
        raise RuntimeError("Bytecode build helper SHA256 mismatch")
    filename = "cdn-openresty-" + (EDGE / "VERSION").read_text().strip() + "-linux-amd64.tar.gz"
    normal = runtime.OUTPUT / filename
    with tarfile.open(normal) as bundle:
        rpms = bundle.extractfile("cdn-openresty/build-rpms.txt").read()
    if any((directory / "build-rpms.txt").read_bytes() != rpms
           for directory in (args.no_lua_dir, args.wrk_dir)):
        raise RuntimeError("Candidate compiler/RPM inputs differ from the normal runtime")
    root = args.output
    if not root.is_absolute() or root.exists() or root.with_name(root.name + "-linux-amd64.tar.gz").exists():
        raise RuntimeError("Output must be a fresh absolute directory; existing kits are never overwritten")
    root.mkdir(parents=True)
    shutil.copytree(args.no_lua_dir, root / "no-lua")
    shutil.copytree(args.wrk_dir, root / "wrk")
    (root / "runtime").mkdir()
    shutil.copyfile(normal, root / "runtime" / filename)
    target = root / "edge/bench"
    target.mkdir(parents=True)
    for source in sorted(HERE.rglob("*")):
        if source.is_file() and "__pycache__" not in source.parts:
            destination = target / source.relative_to(HERE)
            destination.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(source, destination)
    (root / "edge/build").mkdir()
    for name in ("deps.lock.json", "images.lock.json"):
        shutil.copyfile(EDGE / name, root / "edge" / name)
    shutil.copyfile(EDGE / "build/rpms.lock.json", root / "edge/build/rpms.lock.json")
    # package-local.py is a build-host tool, not a deployment entry; include its import inputs for verification.
    for name in ("runtime.py", "fetch.py"):
        shutil.copyfile(EDGE / "build" / name, root / "edge/build" / name)
    manifest = {"task": "M0-11B", "target": "linux/amd64", "builder_image": args.builder_image,
                "runtime_input_sha256": fingerprint, "runtime_archive": "runtime/" + filename,
                "runtime_sha256": digest(normal), "no_lua_sha256": digest(root / "no-lua/nginx-no-lua"),
                "wrk_sha256": digest(root / "wrk/wrk"), "performance_tested": False,
                "machine_parameters": "pending owner input; conf/*.conf.in are unrendered templates",
                "source_sha256": {str(path.relative_to(root)): digest(path)
                                  for path in sorted((root / "edge").rglob("*")) if path.is_file()}}
    (root / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")
    (root / "README.txt").write_text(
        "M0-11B offline candidates: linux/amd64; no performance results.\n\n"
        "Before use, from this extracted directory run:\n"
        "  python3 edge/bench/package-local.py --verify .\n\n"
        "manifest.json records binary hashes, the normal runtime archive and source hashes.\n"
        "no-lua/nginx-no-lua is the standalone no-Lua control binary. wrk/wrk is wrk 4.1.0.\n"
        "edge/bench/conf/*.conf.in and js-challenge.lua are the configuration inputs.\n"
        "edge/bench/prepare.sh defaults to preview and never connects to another host.\n"
        "After owner approval, its explicit host/port/CC worker/CPU parameters render final configs.\n"
        "Keep CC worker/CPU choices identical for both baselines; they are still pending.\n"
        "check-local*.sh is for build-host version/link/nginx -t validation only.\n"
        "Its loopback address and one-worker fixture are not deployment defaults.\n"
        "Do not connect, prepare real hosts, start servers or benchmark until separately approved.\n"
        "M0-11 remains incomplete and M3 has not started. See the repository bench README/runbook.\n")
    write_checksums(root)
    verify(root)
    epoch = json.loads((EDGE / "deps.lock.json").read_text())["source_date_epoch"]
    print("Offline kit:", archive(root, epoch))
    print("Local build inputs verified; no services or benchmark have run.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--verify", type=Path, help="read-only verification of an existing extracted kit")
    parser.add_argument("--execute", action="store_true")
    parser.add_argument("--builder-image")
    parser.add_argument("--no-lua-dir", type=Path)
    parser.add_argument("--wrk-dir", type=Path)
    parser.add_argument("--output", type=Path)
    args = parser.parse_args()
    if args.verify:
        if args.execute:
            parser.error("--verify cannot be combined with --execute")
        print("SHA256 inventory verified:", len(verify(args.verify)), "files")
    elif not args.execute:
        print("PLAN ONLY: package existing verified M0-09 runtime, no-Lua and wrk builds into a fresh offline kit.")
        print("Use --execute --builder-image sha256:<ImageID> --no-lua-dir /abs/build --wrk-dir /abs/build --output /abs/new-kit")
    elif not all((args.builder_image, args.no_lua_dir, args.wrk_dir, args.output)):
        parser.error("--execute requires --builder-image, --no-lua-dir, --wrk-dir and --output")
    else:
        assemble(args)


if __name__ == "__main__":
    main()
