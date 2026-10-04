"""M0-10: permission fallback and secret redaction must fail closed without Docker."""
import contextlib
import importlib.util
import io
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import Mock

SPEC = importlib.util.spec_from_file_location("es_probe", Path(__file__).resolve().parents[3] / "scripts/es-probe.py")
MODULE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(MODULE)


def denial(*actions):
    return "\n".join("403 Forbidden: " + json.dumps({"status": 403, "error": {
        "type": "security_exception", "reason": f"action [{action}] is unauthorized for API key id [FAKE-ID]"
    }}) for action in actions)


class ProbeTests(unittest.TestCase):
    def probe(self):
        MODULE.OUTPUT.mkdir(parents=True, exist_ok=True)
        temporary = tempfile.TemporaryDirectory(dir=MODULE.OUTPUT)
        self.addCleanup(temporary.cleanup)
        probe = MODULE.Probe(Path(temporary.name))
        probe.state = {"arch": "arm64", "version": "9.5.4"}
        for method in ("tls_checks", "provision", "fixtures", "check_documents", "negative_checks", "write_report"):
            setattr(probe, method, Mock())
        return probe

    def verify(self, probe):
        with contextlib.redirect_stdout(io.StringIO()):
            probe.verify()

    def test_create_doc_only_is_always_first(self):
        probe = self.probe()
        probe.new_key = Mock(return_value=(200, "FAKE-NODE-KEY", {"cluster": []}))
        probe.beat = Mock(return_value=(True, ""))
        self.verify(probe)
        probe.new_key.assert_called_once_with([])

    def test_only_approved_action_added_after_observed_denial(self):
        probe = self.probe()
        probe.new_key = Mock(side_effect=[(200, "FAKE-KEY-1", {"cluster": []}),
                                         (200, "FAKE-KEY-2", {"cluster": ["cluster:monitor/main"]})])
        probe.beat = Mock(side_effect=[(False, denial("cluster:monitor/main")), (True, "")])
        self.verify(probe)
        self.assertEqual([call.args[0] for call in probe.new_key.call_args_list], [[], ["cluster:monitor/main"]])

    def test_u007_accepted_main_missing_monitor_action_uses_monitor(self):
        probe = self.probe()
        probe.new_key = Mock(side_effect=[(200, "FAKE-KEY", {"cluster": cluster})
                                         for cluster in ([], ["cluster:monitor/main"], ["monitor"])])
        probe.beat = Mock(side_effect=[(False, denial("cluster:monitor/main")),
                                      (False, denial("cluster:monitor/xpack/license/get")), (True, "")])
        self.verify(probe)
        self.assertEqual([call.args[0] for call in probe.new_key.call_args_list],
                         [[], ["cluster:monitor/main"], ["monitor"]])

    def test_u007_non_monitor_or_unstructured_denial_cannot_expand(self):
        for evidence in (denial("indices:data/write/bulk"), denial("cluster:admin/ilm/put"),
                         denial("cluster:monitor/xpack/license/get", "indices:data/read/search"),
                         "403 cluster:monitor/xpack/license/get", "403 Forbidden: {bad-json}"):
            with self.subTest(evidence=evidence):
                probe = self.probe()
                probe.new_key = Mock(return_value=(200, "FAKE-KEY", {}))
                probe.beat = Mock(side_effect=[(False, denial("cluster:monitor/main")), (False, evidence)])
                with self.assertRaisesRegex(RuntimeError, "STOP"):
                    self.verify(probe)
                self.assertEqual(probe.new_key.call_count, 2)
                probe.write_report.assert_not_called()

    def test_u007_monitor_failure_stops_without_further_expansion(self):
        probe = self.probe()
        probe.new_key = Mock(return_value=(200, "FAKE-KEY", {}))
        probe.beat = Mock(side_effect=[(False, denial("cluster:monitor/main")),
                                      (False, denial("cluster:monitor/xpack/license/get")),
                                      (False, denial("indices:data/write/bulk"))])
        with self.assertRaisesRegex(RuntimeError, "STOP and ask owner"):
            self.verify(probe)
        self.assertEqual(probe.new_key.call_count, 3)

    def test_u007_nested_root_causes_cannot_hide_non_monitor_action(self):
        body = json.loads(denial("cluster:monitor/xpack/license/get").removeprefix("403 Forbidden: "))
        other = json.loads(denial("indices:data/read/search").removeprefix("403 Forbidden: "))
        body["error"]["root_cause"] = [other["error"]]
        probe = self.probe()
        probe.new_key = Mock(return_value=(200, "FAKE-KEY", {}))
        probe.beat = Mock(side_effect=[(False, denial("cluster:monitor/main")),
                                      (False, "403 Forbidden: " + json.dumps(body))])
        with self.assertRaisesRegex(RuntimeError, "Unapproved denied action"):
            self.verify(probe)
        self.assertEqual(probe.new_key.call_count, 2)

    def test_only_structured_403_security_exception_is_a_denial(self):
        for status, kind in ((400, "security_exception"), (403, "illegal_argument_exception")):
            body = json.loads(denial("cluster:monitor/main").removeprefix("403 Forbidden: "))
            body["status"], body["error"]["type"] = status, kind
            self.assertEqual(MODULE.denied_actions("403 Forbidden: " + json.dumps(body)), set())

    def test_unrelated_failure_cannot_expand_privileges(self):
        probe = self.probe()
        probe.new_key = Mock(return_value=(200, "FAKE-KEY", {}))
        probe.beat = Mock(return_value=(False, "TLS certificate invalid"))
        with self.assertRaisesRegex(RuntimeError, "unexpected reason"):
            self.verify(probe)
        probe.new_key.assert_called_once_with([])

    def test_monitor_only_after_es_rejects_action_name(self):
        probe = self.probe()
        probe.key_error = {"reason": "unknown cluster privilege [cluster:monitor/main]"}
        probe.new_key = Mock(side_effect=[(200, "FAKE-KEY-1", {}), (400, None, None),
                                         (200, "FAKE-KEY-2", {"cluster": ["monitor"]})])
        probe.beat = Mock(side_effect=[(False, denial("cluster:monitor/main")), (True, "")])
        self.verify(probe)
        self.assertEqual([call.args[0] for call in probe.new_key.call_args_list],
                         [[], ["cluster:monitor/main"], ["monitor"]])

    def test_unrelated_bad_request_does_not_allow_monitor(self):
        probe = self.probe()
        probe.new_key = Mock(side_effect=[(200, "FAKE-KEY-1", {}), (400, None, None)])
        probe.beat = Mock(return_value=(False, denial("cluster:monitor/main")))
        with self.assertRaisesRegex(RuntimeError, "key creation failed"):
            self.verify(probe)
        self.assertEqual(probe.new_key.call_count, 2)

    def test_sensitive_values_removed_longest_first(self):
        probe = self.probe()
        probe.secrets = ["FAKE-ID", "FAKE-ID:FAKE-SECRET", "FAKE-SECRET"]
        self.assertEqual(probe.redact("FAKE-ID:FAKE-SECRET FAKE-ID"), "[REDACTED] [REDACTED]")

    def test_cleanup_refuses_foreign_project(self):
        probe = self.probe()
        probe.state["project"] = "existing-production"
        probe.command = Mock()
        with self.assertRaisesRegex(RuntimeError, "Refusing cleanup"):
            probe.down()
        probe.command.assert_not_called()


if __name__ == "__main__":
    unittest.main()
