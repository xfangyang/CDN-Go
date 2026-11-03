"""M4-05 owned process runner contract tests; Docker is injected, no service starts."""
import base64
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import stat
import tempfile
import unittest

source = Path(__file__).with_name("m405_monitor_process.py")
spec = importlib.util.spec_from_file_location("m405_process", source)
process = importlib.util.module_from_spec(spec)
spec.loader.exec_module(process)


class FakeDocker:
    def __init__(self):
        self.calls = []
        self.containers = {}
        self.counter = 0
        self.fail_start = False

    def __call__(self, args, env=None):
        self.calls.append((list(args), env))
        if args[1:3] == ["image", "inspect"]:
            return ("sha256:" + "b" * 64 + "\n").encode()
        if args[1] == "inspect":
            return json.dumps(self.containers[args[-1]]).encode()
        if args[1] == "logs":
            return b"MONITOR_TEST_ONLY_FAILURE\nFAKE_UNTRUSTED_REMOTE_BODY_must_not_be_saved\n"
        if args[1] in ("start", "stop", "rm"):
            cid = args[-1]
            if args[1] == "start" and self.fail_start:
                raise process.Failure("M405_PROCESS_COMMAND_FAILED:start")
            if args[1] == "rm":
                del self.containers[cid]
            else:
                self.containers[cid]["status"] = "running" if args[1] == "start" else "exited"
            return (cid + "\n").encode()
        labels, mounts = {}, []
        for index, value in enumerate(args):
            if value == "--label":
                key, value = args[index + 1].split("=", 1)
                labels[key] = value
            if value == "--mount":
                values = dict(part.split("=", 1) for part in args[index + 1].split(",") if "=" in part)
                mounts.append({"Source": values["source"], "Destination": values["target"],
                               "RW": "readonly" not in args[index + 1].split(",")})
        phase = labels["cdn-go.e2e.phase"]
        pid = labels["cdn-go.e2e.point"]
        state = Path(next(m["Source"] for m in mounts if m["Destination"] == "/monitor/state"))
        if args[1] == "run":
            if phase == "register":
                if "CDN_MONITOR_INSTALL_TOKEN" not in env:
                    raise AssertionError("missing private token environment")
                (state / "state").mkdir(mode=0o700)
                for name in ("identity.json", "local-key.json"):
                    path = state / "state" / name
                    path.write_bytes(b"FAKE_ENCRYPTED_PRIVATE_MATERIAL")
                    path.chmod(0o600)
            if phase == "snapshot":
                return json.dumps({"pointId": pid, "registered": True,
                                   "identitySha256": hashlib.sha256(pid.encode()).hexdigest(),
                                   "pendingCount": 1, "pendingSha256": "a" * 64, "completedCount": 2}).encode()
            return b"MONITOR_PING_CAPABILITY_OK\n"
        if args[1] == "create":
            self.counter += 1
            cid = format(self.counter, "064x")
            self.containers[cid] = {"id": cid, "labels": labels, "image": process.IMAGE,
                                    "imageId": "sha256:" + "b" * 64, "status": "created", "user": "0",
                                    "readOnly": True, "capAdd": ["CAP_NET_RAW"], "capDrop": ["ALL"], "mounts": mounts}
            return (cid + "\n").encode()
        raise AssertionError(args[:2])


class ProcessTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix="cdn-m405-process-")
        self.addCleanup(self.temp.cleanup)
        self.ui = Path(self.temp.name).resolve() / "ui"
        self.ui.mkdir(mode=0o700)
        fake_der = b"FAKE_M405_TEST_ONLY_CA"
        self.ca = self.ui / "ca.pem"
        self.ca.write_bytes(b"-----BEGIN CERTIFICATE-----\n" + base64.b64encode(fake_der) + b"\n-----END CERTIFICATE-----\n")
        self.ca.chmod(0o600)
        self.artifact = self.ui / "raw-monitor"
        self.artifact.write_bytes(b"FAKE_TEST_ONLY_ARTIFACT_BYTES")
        self.artifact.chmod(0o600)
        self.value = {"schema": 1, "runId": "FAKE-m405-owned-run", "probeAddress": "192.168.0.50",
                      "masterUrl": process.MASTER, "masterCaFile": str(self.ca),
                      "masterCaSha256": hashlib.sha256(fake_der).hexdigest(), "probeCaFile": str(self.ca),
                      "artifactFile": str(self.artifact), "artifactSha256": process.digest(self.artifact),
                      "artifactVersion": "1.0.0-test-only", "points": [
                          {"pointId": str(i), "installToken": base64.urlsafe_b64encode(bytes([0xFA]) * 32).decode().rstrip("="),
                           "runtime": {"heartbeat_interval_seconds": 10, "poll_interval_seconds": 2,
                                       "request_timeout_ms": 1000, "concurrency": 2}} for i in (9007199254740993, 9007199254740994)]}
        self.path = self.ui / "monitor-process-material.json"
        process.atomic(self.path, self.value)
        self.docker = FakeDocker()
        self.runner = process.Runner(self.path, self.docker)

    # U-063/U-064: only the original registered containers/state resume, with no token or re-probe path.
    def test_register_stop_resume_and_private_metadata(self):
        first = self.runner.register()
        self.assertEqual(first["status"], "RUNNING")
        self.assertEqual(len(first["points"]), 2)
        self.assertEqual(stat.S_IMODE(self.runner.binary.stat().st_mode), 0o700)
        self.assertEqual(stat.S_IMODE(self.artifact.stat().st_mode), 0o600)
        stopped = self.runner.stop()
        self.assertEqual(stopped["status"], "STOPPED")
        old_ids = set(self.docker.containers)
        before = len([c for c, _ in self.docker.calls if c[1] == "create"])
        resumed = self.runner.resume()
        self.assertEqual(resumed["status"], "RUNNING")
        self.assertEqual(set(self.docker.containers), old_ids)
        self.assertEqual(before, len([c for c, _ in self.docker.calls if c[1] == "create"]))
        for pid, snapshot in resumed["points"].items():
            self.assertEqual(snapshot["identitySha256"], stopped["points"][pid]["identitySha256"])
            self.assertEqual(snapshot["pendingCount"], 1)
        for args, env in self.docker.calls:
            for point in self.value["points"]:
                self.assertNotIn(point["installToken"], " ".join(args))
            if env and "CDN_MONITOR_INSTALL_TOKEN" in env:
                self.assertIn("register", args)
                self.assertIn("-e", args)
        raw = process.private_read(self.runner.receipt)
        self.assertNotIn(self.value["points"][0]["installToken"].encode(), raw)
        self.assertNotIn("installToken", json.dumps(resumed))

    # M4-05: metadata, private permissions and exact bound state are not replaceable during resume.
    def test_reject_changed_state_and_new_registration(self):
        self.runner.register()
        self.runner.stop()
        with self.assertRaisesRegex(process.Failure, "EXISTING_RUN"):
            self.runner.register()
        path = self.runner.state(self.value["points"][0]["pointId"]) / "state/identity.json"
        path.write_bytes(b"FAKE_REPLACEMENT_IDENTITY")
        with self.assertRaisesRegex(process.Failure, "RETAINED_STATE_CHANGED"):
            self.runner.resume()
        self.path.chmod(0o644)
        with self.assertRaisesRegex(process.Failure, "PRIVATE_MATERIAL"):
            process.Runner(self.path, self.docker)

    # M4-05: foreign labels prevent stop/removal even when a private receipt names that container.
    def test_foreign_container_and_failure_cleanup(self):
        self.docker.fail_start = True
        with self.assertRaises(process.Failure):
            self.runner.register()
        owner = process.decode(process.private_read(self.runner.receipt))
        self.assertEqual(owner["status"], "FAILED")
        self.assertEqual(self.docker.containers, {})
        self.assertTrue((self.runner.state(self.value["points"][0]["pointId"]) / "state/identity.json").exists())

    def test_refuse_foreign_labels_before_stopping(self):
        self.runner.register()
        cid = next(iter(self.docker.containers))
        self.docker.containers[cid]["labels"]["cdn-go.e2e.run"] = "FAKE_OTHER_RUN"
        calls = len(self.docker.calls)
        with self.assertRaisesRegex(process.Failure, "OWNERSHIP_CHANGED"):
            self.runner.stop()
        self.assertFalse(any(c[1] in ("stop", "rm") for c, _ in self.docker.calls[calls:]))


if __name__ == "__main__":
    unittest.main()
