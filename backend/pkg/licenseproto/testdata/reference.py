#!/usr/bin/env python3
"""M1-02 independent reference: Python stdlib JSON/SHA/HMAC + OpenSSL Ed25519.

All identities and key derivation labels are deliberately fake test data.
Default checks the committed vector; --write replaces it intentionally.
No Go implementation is imported or executed. Requires OpenSSL 3.x.
"""

import argparse
import base64
import hashlib
import hmac
import json
from pathlib import Path
import subprocess
import tempfile


def canonical(value):
    # v1 deliberately fixes Go encoding/json escaping, not RFC 8785/JCS.
    return (json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":"))
            .replace("<", "\\u003c").replace(">", "\\u003e").replace("&", "\\u0026")
            .replace("\u2028", "\\u2028").replace("\u2029", "\\u2029"))


def reference():
    machine_id = "FAKE-MACHINE-ID-FOR-M1-02\n"
    product_uuid = "FAKE-PRODUCT-UUID-FOR-M1-02\n"
    machine_code = hashlib.sha256((machine_id + "|" + product_uuid).encode()).hexdigest()
    machine_hash = hashlib.sha256(machine_code.encode("ascii")).hexdigest()
    seed_label = "CDN-GO TEST ONLY M1-02 ED25519 SEED; NEVER USE IN PRODUCTION"
    credential_label = "CDN-GO TEST ONLY M1-02 HMAC KEY; NEVER USE IN PRODUCTION"
    grant = {
        "schema": "v1", "license_id": "9007199254740993",
        "customer_name": '测试客户 <>& / "\\\n\t\b\f\r 😀 e\u0301 \u2028\u2029',
        "deployment_id": "12345678-1234-4234-8234-123456789abc",
        "bound_ip": "2001:db8::42", "machine_code_hash": machine_hash,
        "node_limit": 32, "features": ["waf", "stream", "测试/😀"],
        "valid_from": "2026-10-13T00:00:00Z", "expires_at": "2027-10-13T00:00:00Z",
        "grace_days": 7, "offline_lease_until": "2026-10-16T00:00:00Z",
        "issued_at": "2026-10-13T00:00:00Z", "binding_generation": "9223372036854775807",
    }
    raw = canonical(grant)
    signing_input = "cdn-go-license-grant-v1\n" + raw
    with tempfile.TemporaryDirectory(prefix="cdn-test-vector-") as tmp:
        root = Path(tmp)
        # RFC 8410 Ed25519 PKCS#8 wrapper for a 32-byte test-only seed.
        key = root / "test-only.der"
        key.write_bytes(bytes.fromhex("302e020100300506032b657004220420") + hashlib.sha256(seed_label.encode()).digest())
        key.chmod(0o600)
        payload = root / "input"
        payload.write_bytes(signing_input.encode())
        public = subprocess.check_output(["openssl", "pkey", "-inform", "DER", "-in", str(key), "-pubout", "-outform", "DER"])
        assert public[:12] == bytes.fromhex("302a300506032b6570032100")
        pub_file = root / "public.der"
        pub_file.write_bytes(public)
        signature = subprocess.check_output(["openssl", "pkeyutl", "-sign", "-rawin", "-keyform", "DER", "-inkey", str(key), "-in", str(payload)])
        sig_file = root / "signature"
        sig_file.write_bytes(signature)
        subprocess.run(["openssl", "pkeyutl", "-verify", "-rawin", "-pubin", "-keyform", "DER", "-inkey", str(pub_file), "-in", str(payload), "-sigfile", str(sig_file)], check=True, capture_output=True)
    body = '{"bindingGeneration":"9223372036854775807","machineCode":"' + machine_code + '","nodeCount":2,"siteCount":"9007199254740993","masterVersion":"test-only"}\n'
    timestamp = "1791849600"
    nonce = "00112233445566778899aabbccddeeff"
    path = "/license/client/v1/check"
    digest = hashlib.sha256(body.encode()).hexdigest()
    request_input = "\n".join(["POST", path, timestamp, nonce, digest])
    return {
        "provenance": "M1-02 Python stdlib + OpenSSL 3.x; test-only labels; run reference.py to independently verify",
        "seed_label": seed_label, "public_key_hex": public[12:].hex(),
        "grant": grant, "canonical": raw, "signing_input": signing_input,
        "signing_input_sha256": hashlib.sha256(signing_input.encode()).hexdigest(),
        "signature": base64.urlsafe_b64encode(signature).decode().rstrip("="),
        "request": {"credential_label": credential_label, "method": "POST", "path": path, "deployment": grant["deployment_id"], "timestamp": timestamp, "nonce": nonce, "body": body, "body_sha256": digest, "signing_input": request_input, "signature": hmac.new(hashlib.sha256(credential_label.encode()).digest(), request_input.encode(), hashlib.sha256).hexdigest()},
        "machine": {"machine_id": machine_id, "product_uuid": product_uuid, "code": machine_code, "stored_hash": machine_hash, "fallback_code": hashlib.sha256(machine_id.encode()).hexdigest()},
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--write", action="store_true")
    args = parser.parse_args()
    target = Path(__file__).with_name("v1-vectors.json")
    actual = reference()
    if args.write:
        target.write_text(json.dumps(actual, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        print("M1-02 reference vectors written")
    else:
        if json.loads(target.read_text(encoding="utf-8")) != actual:
            raise SystemExit("M1-02 reference vectors differ")
        print("M1-02 independent JSON / SHA256 / HMAC / OpenSSL Ed25519 vectors: PASS")
