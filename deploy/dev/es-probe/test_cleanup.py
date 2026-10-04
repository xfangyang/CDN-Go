"""M0-10: failed revocation must not leak the isolated probe or credentials."""
import base64
import contextlib
import importlib.util
import io
import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import Mock, patch

SPEC = importlib.util.spec_from_file_location("es_probe_cleanup", Path(__file__).resolve().parents[3] / "scripts/es-probe.py")
MODULE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(MODULE)


class CleanupTests(unittest.TestCase):
    def probe(self):
        MODULE.OUTPUT.mkdir(parents=True, exist_ok=True)
        temporary = tempfile.TemporaryDirectory(dir=MODULE.OUTPUT)
        self.addCleanup(temporary.cleanup)
        probe = MODULE.Probe(Path(temporary.name))
        probe.state = {"project": "cdn-go-m010-012345abcdef", "password": "FAKE-PROBE-PASSWORD",
                       "address": "127.0.0.1:12345", "keys": ["FAKE-API-KEY-ID"]}
        probe.secrets = [probe.state["password"]]
        probe.save()
        for name in ("certs", "logs"):
            (probe.directory / name).mkdir()
        probe.compose = Mock(return_value=subprocess.CompletedProcess([], 0, "", ""))
        owned = json.dumps([{"Labels": {"cdn-go.probe": probe.state["project"]}}])
        probe.command = Mock(side_effect=[subprocess.CompletedProcess([], 0, "", ""),
                                          subprocess.CompletedProcess([], 0, owned, ""),
                                          subprocess.CompletedProcess([], 0, "", "")])
        return probe

    def clean(self, probe):
        output = io.StringIO()
        with contextlib.redirect_stdout(output):
            probe.down()
        return output.getvalue()

    def test_http_revocation_failure_still_destroys_owned_resources(self):
        probe = self.probe()
        probe.request = Mock(return_value=(500, {"error": "FAKE-ERROR"}))
        output = self.clean(probe)
        probe.compose.assert_called_once_with("down", "--volumes", "--remove-orphans", check=False)
        self.assertIn("Key invalidation failed", output)
        self.assertIn("Removed this probe's containers", output)
        self.assertFalse(probe.state_path.exists())
        self.assertFalse((probe.directory / "certs").exists())
        self.assertFalse((probe.directory / "logs").exists())
        self.assertEqual(probe.command.call_args.args[0],
                         ["docker", "volume", "rm", "cdn-go-m010-012345abcdef-certs"])

    def test_revocation_connection_failure_does_not_prevent_cleanup(self):
        probe = self.probe()
        probe.request = Mock(side_effect=OSError("FAKE connection closed"))
        output = self.clean(probe)
        self.assertIn("FAKE connection closed", output)
        probe.compose.assert_called_once()
        self.assertFalse(probe.state_path.exists())

    def test_per_key_revocation_errors_are_reported_before_resource_cleanup(self):
        probe = self.probe()
        probe.request = Mock(return_value=(200, {"error_count": 1}))
        self.assertIn("Key invalidation failed", self.clean(probe))
        self.assertFalse(probe.state_path.exists())

    def test_failed_resource_cleanup_retains_private_state_for_retry(self):
        probe = self.probe()
        probe.request = Mock(return_value=(500, {}))
        probe.compose.return_value = subprocess.CompletedProcess([], 1, "", "FAKE cleanup error")
        with contextlib.redirect_stdout(io.StringIO()):
            with self.assertRaisesRegex(RuntimeError, "private state retained"):
                probe.down()
        self.assertTrue(probe.state_path.exists())
        self.assertTrue((probe.directory / "certs").exists())
        self.assertEqual(probe.command.call_args.args[0],
                         ["docker", "volume", "rm", "cdn-go-m010-012345abcdef-certs"])

    def test_foreign_certificate_volume_is_not_removed_and_state_is_retained(self):
        probe = self.probe()
        probe.request = Mock(return_value=(200, {"error_count": 0}))
        probe.command.side_effect = [subprocess.CompletedProcess([], 0, "", ""),
                                     subprocess.CompletedProcess([], 0, '[{"Labels": {}}]', "")]
        with self.assertRaisesRegex(RuntimeError, "unowned certificate volume"):
            self.clean(probe)
        self.assertEqual(probe.command.call_count, 2)
        self.assertTrue(probe.state_path.exists())

    def test_resumed_state_redacts_basic_auth_encoding(self):
        probe = self.probe()
        resumed = MODULE.Probe(probe.directory)
        encoded = base64.b64encode(b"elastic:FAKE-PROBE-PASSWORD").decode()
        self.assertEqual(resumed.redact("Basic " + encoded), "Basic [REDACTED]")

    def test_newly_prepared_state_redacts_basic_auth_before_first_command(self):
        probe = self.probe()
        probe.state = {}
        probe.command = Mock(side_effect=RuntimeError("FAKE stop before Docker execution"))
        with patch.object(MODULE.secrets, "token_urlsafe", return_value="FAKE-PROBE-PASSWORD"):
            with self.assertRaisesRegex(RuntimeError, "FAKE stop"):
                probe.prepare()
        encoded = base64.b64encode(b"elastic:FAKE-PROBE-PASSWORD").decode()
        self.assertEqual(probe.redact("Basic " + encoded), "Basic [REDACTED]")


if __name__ == "__main__":
    unittest.main()
