#!/usr/bin/env python3
"""M0-09: fetch only pinned artifacts; never repair a checksum mismatch silently."""
import argparse
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile
import tarfile
import urllib.request

EDGE = Path(__file__).resolve().parents[1]


def digest(path):
    value = hashlib.sha256()
    with path.open("rb") as source:
        for chunk in iter(lambda: source.read(1024 * 1024), b""):
            value.update(chunk)
    return value.hexdigest()


def fetch(item, directory):
    path = directory / item["file"]
    if not path.exists():
        partial = path.with_name(path.name + ".partial")
        with urllib.request.urlopen(item["url"], timeout=120) as source, partial.open("wb") as output:
            while True:
                chunk = source.read(1024 * 1024)
                if not chunk:
                    break
                output.write(chunk)
        if digest(partial) != item["sha256"]:
            raise RuntimeError("SHA256 mismatch (stopped): " + item["file"])
        partial.replace(path)
    if digest(path) != item["sha256"]:
        raise RuntimeError("cached SHA256 mismatch (stopped): " + item["file"])
    return path


def verify_signatures(sources, directory):
    with tempfile.TemporaryDirectory(prefix="cdn-source-gpg-") as keyring:
        for item in sources:
            signature = item.get("signature")
            if not signature:
                continue
            command = ["gpg", "--batch", "--homedir", keyring]
            subprocess.run(command + ["--import", str(EDGE / signature["key"])], check=True,
                           stdout=subprocess.PIPE, stderr=subprocess.PIPE)
            result = subprocess.run(command + ["--status-fd", "1", "--verify",
                                    str(directory / signature["file"]), str(directory / item["file"])],
                                    stdout=subprocess.PIPE, stderr=subprocess.PIPE, encoding="utf-8", errors="replace")
            valid = [line.split() for line in result.stdout.splitlines()
                     if line.startswith("[GNUPG:] VALIDSIG ")]
            if result.returncode or not any(row[-1] == signature["primary_fingerprint"] for row in valid):
                raise RuntimeError("signature verification failed (stopped): " + item["file"]
                                   + "\n" + result.stderr)
            print("VALIDSIG", item["file"], signature["primary_fingerprint"], flush=True)


def verify_bundled_components(directory):
    lock = json.loads((EDGE / "bundled-components.lock.json").read_text())
    components = {}
    records = []
    with tarfile.open(str(directory / lock["archive"])) as archive:
        for item in archive.getmembers():
            parts = item.name.split("/")
            if len(parts) > 3 and parts[1] == "bundle" and item.isfile():
                components.setdefault(parts[2], []).append(item)
        for name, items in sorted(components.items()):
            value = hashlib.sha256()
            for item in sorted(items, key=lambda entry: entry.name):
                value.update("/".join(item.name.split("/")[3:]).encode() + b"\0"
                             + archive.extractfile(item).read() + b"\0")
            records.append({"component": name, "source_files": len(items), "tree_sha256": value.hexdigest()})
    if records != lock["components"]:
        raise RuntimeError("Bundled component source checksum mismatch (stopped)")
    print("Bundled component trees verified:", len(records), flush=True)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--verify-signatures", action="store_true")
    parser.add_argument("--directory", type=Path, default=EDGE / ".work/sources")
    args = parser.parse_args()
    args.directory.mkdir(parents=True, exist_ok=True)
    sources = json.loads((EDGE / "deps.lock.json").read_text())["sources"]
    for item in sources:
        fetch(item, args.directory)
        if "signature" in item:
            fetch(item["signature"], args.directory)
        print("SHA256 OK", item["file"], flush=True)
    if args.verify_signatures:
        verify_signatures(sources, args.directory)
    verify_bundled_components(args.directory)


if __name__ == "__main__":
    main()
