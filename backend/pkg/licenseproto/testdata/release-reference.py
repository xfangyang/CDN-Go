#!/usr/bin/env python3
"""M1-07 independent canonical JSON / OpenSSL Ed25519 release vector, test data only."""
import argparse
import base64
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile

from reference import canonical


def reference():
    label = "CDN-GO TEST ONLY M1-07 RELEASE SEED; NEVER USE IN PRODUCTION"
    manifest = {
        "schema": "v1", "version": "0.0.0-test-only", "channel": "trial",
        "published_at": "2026-10-16T00:00:00Z", "minimum_upgrade_version": "0.0.0",
        "files": [{"name": name, "sha256": hashlib.sha256(content).hexdigest(), "size": len(content)}
                  for name, content in [("install-master.sh", b"# TEST ONLY; no installation\n"),
                                        ("test-only-master.tar.gz", b"TEST ONLY; not a distributable package\n")]],
    }
    raw = canonical(manifest)
    with tempfile.TemporaryDirectory(prefix="cdn-test-release-vector-") as tmp:
        root = Path(tmp)
        key = root / "test-only.der"
        key.write_bytes(bytes.fromhex("302e020100300506032b657004220420") + hashlib.sha256(label.encode()).digest())
        key.chmod(0o600)
        payload = root / "payload"
        payload.write_bytes(("cdn-go-release-manifest-v1\n" + raw).encode())
        public = subprocess.check_output(["openssl", "pkey", "-inform", "DER", "-in", str(key), "-pubout", "-outform", "DER"])
        sig = subprocess.check_output(["openssl", "pkeyutl", "-sign", "-rawin", "-keyform", "DER", "-inkey", str(key), "-in", str(payload)])
    return {"provenance": "M1-07 Python stdlib + OpenSSL Ed25519; test-only labels",
            "seed_label": label, "public_key_hex": public[12:].hex(), "manifest": manifest,
            "canonical": raw, "signature": base64.urlsafe_b64encode(sig).decode().rstrip("=")}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--write", action="store_true")
    args = parser.parse_args()
    target = Path(__file__).with_name("release-vectors.json")
    actual = reference()
    if args.write:
        target.write_text(json.dumps(actual, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
        print("M1-07 test-only release vector written")
    else:
        if json.loads(target.read_text(encoding="utf-8")) != actual:
            raise SystemExit("M1-07 release vector differs")
        print("M1-07 independent JSON / OpenSSL Ed25519 release vector: PASS")
