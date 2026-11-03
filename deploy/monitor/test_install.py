"""M4-05/U-064: isolated filesystem/command fixtures, with real Ed25519 proof verification."""
import argparse
import base64
import copy
import importlib.util
import json
import os
from pathlib import Path
import shutil
import struct
import tempfile
import unittest

HERE = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("monitor_install", HERE / "install.py")
install = importlib.util.module_from_spec(spec)
spec.loader.exec_module(install)


class Channel:
    def __init__(self, binding, artifact):
        self.binding, self.artifact = binding, artifact
        self.requests = []

    def get(self, path, maximum):
        self.requests.append(path)
        raw = install.encode(self.binding) if path.endswith("/installation") else self.artifact
        if len(raw) > maximum:
            install.fail("MONITOR_DOWNLOAD_TOO_LARGE")
        return raw


class MonitorInstallTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        if not shutil.which("openssl"):
            raise unittest.SkipTest("explicit OpenSSL Ed25519 capability required")

    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix="cdn-m405-install-")
        self.addCleanup(self.temp.cleanup)
        self.work = Path(self.temp.name).resolve()
        self.root = self.work / "cdn-go/monitor"
        self.units = self.work / "systemd"
        self.units.mkdir()
        self.private = self.work / "FAKE-test-only-key.pem"
        self.public = self.work / "FAKE-test-only-public.pem"
        install.run(["openssl", "genpkey", "-algorithm", "ED25519", "-out", str(self.private)])
        install.run(["openssl", "pkey", "-in", str(self.private), "-pubout", "-out", str(self.public)])
        self.public.chmod(0o600)
        der = install.run(["openssl", "pkey", "-pubin", "-in", str(self.public), "-outform", "DER"])
        self.ca = self.work / "FAKE-ca.pem"
        install.atomic(self.ca, b"FAKE_CA_FIXTURE_NOT_USED_FOR_NETWORK")
        self.raw = bytearray(b"\x7fELF\x02\x01" + bytes(58))
        self.raw[18:20] = struct.pack("<H", 62)
        self.raw = bytes(self.raw) + b"FAKE_SIGNED_MONITOR_ELF_FIXTURE"
        manifest = {"schema": "v1", "version": "1.0.0-test-only", "channel": "trial",
                    "published_at": "2026-11-02T00:00:00Z", "minimum_upgrade_version": "1.0.0-test-only",
                    "files": [{"name": "cdn-monitor-linux-amd64", "size": len(self.raw), "sha256": install.digest(self.raw)}]}
        canonical = install.encode(manifest)
        data, signature = self.work / "data", self.work / "sig"
        data.write_bytes(b"cdn-go-release-manifest-v1\n" + canonical)
        install.run(["openssl", "pkeyutl", "-sign", "-inkey", str(self.private), "-rawin", "-in", str(data), "-out", str(signature)])
        self.binding = {"version": manifest["version"], "manifest_sha256": install.digest(canonical),
                        "name": "cdn-monitor-linux-amd64", "size": str(len(self.raw)), "sha256": install.digest(self.raw),
                        "manifest": base64.b64encode(canonical).decode(),
                        "signature": base64.urlsafe_b64encode(signature.read_bytes()).decode().rstrip("="),
                        "runtime": {"heartbeat_interval_seconds": 10, "poll_interval_seconds": 2,
                                    "request_timeout_ms": 1000, "concurrency": 2}}
        self.args = argparse.Namespace(repair=False, master_url="https://master.example.invalid:9443",
                                       ca_file=self.ca, ca_sha256="a" * 64, release_public_key_file=self.public,
                                       release_public_key_sha256=install.digest(der), version=manifest["version"],
                                       artifact_file=None, _token=base64.urlsafe_b64encode(bytes([0xFA]) * 32).decode().rstrip("="))
        self.calls = []
        self.fail_stop = False
        self.master_loaded = False
        self.installer = install.Installer(self.root, self.units, self.runner)

    def runner(self, args, env=None):
        self.calls.append(args)
        if args[0] == "openssl":
            return install.run(args, env)
        if args[0] == "systemctl":
            if args[1] == "show":
                if args[2].startswith("cdn-master"):
                    return b"loaded\n" if self.master_loaded else b"not-found\n"
                return b"inactive\n" if "--property=ActiveState" in args else b"not-found\n"
            if args[1] == "stop" and self.fail_stop:
                install.fail("MONITOR_COMMAND_FAILED:systemctl")
            return b""
        if args[1] == "version":
            return b"1.0.0-test-only\n"
        if args[1] == "prepare":
            self.assertIn("CDN_MONITOR_INSTALL_TOKEN", env)
            for name in ("identity.json", "local-key.json", "FAKE-pending-result"):
                install.atomic(self.root / "state" / name, b"FAKE_ENCRYPTED_MONITOR_MATERIAL")
        if args[1] == "register":
            self.assertIn("--repair", args)
            self.assertIsNone(env)
        return b""

    def fresh(self, binding=None, raw=None):
        return self.installer.install(self.args, Channel(binding or self.binding, raw or self.raw))

    # U-064: ordinary uninstall preserves every identity/config/pending byte and all unrelated resources.
    def test_uninstall_retains_and_repair_reuses(self):
        owner = self.fresh()
        node = self.root.parent / "agent/FAKE-other-product"
        install.atomic(node, b"FAKE_NODE_UNCHANGED")
        retained = [Path(p) for p in owner["retained"] if Path(p).is_file() and not p.endswith("report.json")]
        retained += list((self.root / "state").iterdir())
        hashes = {p: install.digest(p.read_bytes()) for p in retained}
        result = self.installer.uninstall()
        self.assertEqual(result["status"], "UNINSTALLED")
        self.assertFalse(self.installer.binary.exists())
        self.assertFalse(self.installer.unit.exists())
        for path, expected in hashes.items():
            self.assertEqual(install.digest(path.read_bytes()), expected, path)
        self.assertEqual(node.read_bytes(), b"FAKE_NODE_UNCHANGED")
        self.assertEqual(self.installer.uninstall()["status"], "UNINSTALLED")
        artifact = self.work / "original-verified-artifact"
        artifact.write_bytes(self.raw)
        artifact.chmod(0o600)
        args = argparse.Namespace(repair=True, master_url=None, ca_file=None, ca_sha256=None,
                                  release_public_key_file=None, release_public_key_sha256=None,
                                  version=None, artifact_file=artifact, _token="")
        self.installer.install(args)
        self.assertEqual(self.installer.binary.read_bytes(), self.raw)
        for path, expected in hashes.items():
            self.assertEqual(install.digest(path.read_bytes()), expected, path)

    # U-064: never replace retained identity, introduce a new token, or silently recreate missing trust/state.
    def test_existing_new_token_and_missing_material_rejected(self):
        self.fresh()
        with self.assertRaises(install.Failure):
            self.fresh()
        args = copy.copy(self.args)
        args.repair = True
        with self.assertRaises(install.Failure):
            self.installer.install(args)
        args = argparse.Namespace(repair=True, master_url=None, ca_file=None, ca_sha256=None,
                                  release_public_key_file=None, release_public_key_sha256=None,
                                  version=None, artifact_file=None, _token="")
        (self.root / "state/local-key.json").unlink()
        before = (self.root / "state/identity.json").read_bytes()
        with self.assertRaises(FileNotFoundError):
            self.installer.install(args)
        self.assertEqual((self.root / "state/identity.json").read_bytes(), before)

    # §15.3/U-064: reject master machines and do not follow a replaced executable or parent symlink.
    def test_master_and_symlink_guard(self):
        self.fresh()
        self.master_loaded = True
        with self.assertRaisesRegex(install.Failure, "MASTER_INSTALLED"):
            self.installer.uninstall()
        self.master_loaded = False
        other = self.work / "FAKE-shared-file"
        other.write_bytes(b"FAKE_SHARED_DO_NOT_DELETE")
        self.installer.binary.unlink()
        self.installer.binary.symlink_to(other)
        with self.assertRaisesRegex(install.Failure, "PARTIAL_UNINSTALL"):
            self.installer.uninstall()
        self.assertEqual(other.read_bytes(), b"FAKE_SHARED_DO_NOT_DELETE")
        self.assertTrue(self.installer.binary.is_symlink())
        outside = self.work / "outside"
        outside.mkdir()
        link = self.work / "linked-parent"
        link.symlink_to(outside)
        with self.assertRaises(install.Failure):
            install.Installer(link / "monitor", self.units, self.runner)

    # §15.3: per-item failure retains ownership/report and permits safe retry without touching foreign files.
    def test_failure_summary_and_retry(self):
        self.fresh()
        self.fail_stop = True
        with self.assertRaisesRegex(install.Failure, "PARTIAL_UNINSTALL"):
            self.installer.uninstall()
        self.assertTrue(self.installer.binary.exists())
        self.assertTrue(self.installer.unit.exists())
        report = json.loads((self.root / "install/report.json").read_text())
        self.assertEqual(report["status"], "PARTIAL")
        self.assertEqual(len(report["failures"]), 2)
        self.fail_stop = False
        self.assertEqual(self.installer.uninstall()["status"], "UNINSTALLED")

    # M4-05: signature/pinned trust/whole-file digest are checked before executing any downloaded bytes.
    def test_trust_chain_precedes_execution(self):
        for kind in ("signature", "key", "digest", "runtime"):
            with self.subTest(kind=kind):
                binding, args = copy.deepcopy(self.binding), copy.copy(self.args)
                if kind == "signature":
                    binding["signature"] = base64.urlsafe_b64encode(bytes(64)).decode().rstrip("=")
                elif kind == "key":
                    args.release_public_key_sha256 = "0" * 64
                elif kind == "digest":
                    binding["sha256"] = "0" * 64
                else:
                    binding["runtime"]["poll_interval_seconds"] = 0
                self.calls.clear()
                with self.assertRaises(install.Failure):
                    self.installer.install(args, Channel(binding, self.raw))
                self.assertFalse(self.root.exists())
                self.assertFalse(any(Path(c[0]).name == "cdn-monitor" for c in self.calls))

    # M4-05: fixed explicit runtime and current stable supported-system admission; no legacy probe defaults.
    def test_runtime_platform_and_no_purge(self):
        for field in self.binding["runtime"]:
            value = dict(self.binding["runtime"])
            value.pop(field)
            with self.assertRaises(install.Failure):
                install.runtime_parameters(value)
        install.supported('ID=debian\nVERSION_ID="12"\nPRETTY_NAME="Debian stable"', "x86_64")
        with self.assertRaises(install.Failure):
            install.supported('ID=debian\nVERSION_ID="12"\nPRETTY_NAME="Debian testing"', "x86_64")
        self.assertNotIn("purge", install.Installer.__dict__)

    # M4-05/U-064: concurrent maintenance and a foreign ownership entry cannot expand removal scope.
    def test_maintenance_lock_and_ownership_scope(self):
        path = self.work / "maintenance.lock"
        with install.installer_lock(path):
            with self.assertRaisesRegex(install.Failure, "ALREADY_RUNNING"):
                with install.installer_lock(path):
                    self.fail("second lock acquired")
        self.fresh()
        owner = self.installer.load()
        foreign = self.root.parent / "agent/keep"
        install.atomic(foreign, b"FAKE_FOREIGN_UNCHANGED")
        owner["files"][0] = {"path": str(foreign), "sha256": install.digest(foreign.read_bytes())}
        install.atomic(self.installer.manifest, install.encode(owner))
        with self.assertRaisesRegex(install.Failure, "OWNERSHIP_INVALID"):
            self.installer.uninstall()
        self.assertEqual(foreign.read_bytes(), b"FAKE_FOREIGN_UNCHANGED")


if __name__ == "__main__":
    unittest.main()
