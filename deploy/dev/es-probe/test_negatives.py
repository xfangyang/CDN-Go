"""M0-10 / U-007: permission negatives must prove denial of valid requests."""
import copy
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import Mock
from urllib.parse import parse_qs, urlsplit

SPEC = importlib.util.spec_from_file_location("es_probe_negatives", Path(__file__).resolve().parents[3] / "scripts/es-probe.py")
MODULE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(MODULE)

FAKE_KEY = "FAKE-NODE-API-KEY"
DOCUMENT = {"_index": ".ds-cdn-access-2026.10.03-000001", "_id": "FAKE-ingested-request-id",
            "_seq_no": 17, "_primary_term": 3,
            "_source": {"@timestamp": "2026-10-03T00:00:00.000Z", "node_id": 9007199254740993,
                        "request_id": "FAKE-ingested-request-id", "agent": {"type": "filebeat"}}}


def security_error():
    return {"error": {"type": "security_exception", "reason": "FAKE denied action"}}


class NegativeTests(unittest.TestCase):
    def probe(self, *, overwrite_response=None, bulk_response=None, changed_original=False):
        MODULE.OUTPUT.mkdir(parents=True, exist_ok=True)
        temporary = tempfile.TemporaryDirectory(dir=MODULE.OUTPUT)
        self.addCleanup(temporary.cleanup)
        probe = MODULE.Probe(Path(temporary.name))
        probe.documents = {"cdn-access": copy.deepcopy(DOCUMENT)}
        doc_path = "/" + DOCUMENT["_index"] + "/_doc/" + DOCUMENT["_id"]

        def request(method, path, data=None, *, key=None, raw=False):
            if key is None:
                if method == "GET" and path == doc_path:
                    original = copy.deepcopy(DOCUMENT)
                    if changed_original:
                        original["_source"]["node_id"] = 1
                    return 200, original
                if method == "GET" and path == "/_data_stream/cdn-access":
                    return 200, {"data_streams": [{"name": "cdn-access"}]}
                self.fail("Unexpected administrator request: " + method + " " + path)
            self.assertEqual(key, FAKE_KEY)
            if path.startswith("/_cluster/state/metadata?"):
                return 200, {"metadata": {"indices": {DOCUMENT["_index"]: {"state": "open"}}}}
            if path.startswith("/_nodes/stats?"):
                return 200, {"nodes": {"FAKE-NODE": {"jvm": {"mem": {"heap_used_in_bytes": 123}}}}}
            if path == "/_bulk":
                self.assertEqual(method, "POST")
                self.assertTrue(raw)
                return bulk_response if bulk_response is not None else (403, security_error())
            if method == "PUT" and path.startswith(doc_path):
                return overwrite_response if overwrite_response is not None else (403, security_error())
            return 403, security_error()

        probe.request = Mock(side_effect=request)
        return probe

    def test_real_document_and_compare_and_swap_are_used_for_both_overwrite_forms(self):
        probe = self.probe()
        probe.negative_checks(FAKE_KEY)
        calls = probe.request.call_args_list
        doc_path = "/" + DOCUMENT["_index"] + "/_doc/" + DOCUMENT["_id"]
        node_gets = [call for call in calls if call.args[:2] == ("GET", doc_path) and call.kwargs.get("key") == FAKE_KEY]
        self.assertEqual(len(node_gets), 1)
        updates = [call for call in calls if call.args[:2] == ("POST", "/" + DOCUMENT["_index"] + "/_update/" + DOCUMENT["_id"])]
        self.assertEqual(len(updates), 1)
        overwrites = [call for call in calls if call.args[0] == "PUT" and urlsplit(call.args[1]).path == doc_path]
        self.assertEqual(len(overwrites), 1)
        overwrite = overwrites[0]
        self.assertEqual(parse_qs(urlsplit(overwrite.args[1]).query), {"if_seq_no": ["17"], "if_primary_term": ["3"]})
        self.assertEqual(overwrite.kwargs["key"], FAKE_KEY)
        changed = dict(DOCUMENT["_source"], node_id=1)
        self.assertEqual(overwrite.args[2], changed)
        bulks = [call for call in calls if call.args[:2] == ("POST", "/_bulk")]
        self.assertEqual(len(bulks), 1)
        self.assertEqual(bulks[0].kwargs, {"key": FAKE_KEY, "raw": True})
        metadata, payload = [json.loads(line) for line in bulks[0].args[2].splitlines()]
        self.assertEqual(metadata, {"index": {"_index": DOCUMENT["_index"], "_id": DOCUMENT["_id"],
                                             "if_seq_no": 17, "if_primary_term": 3}})
        self.assertEqual(payload, changed)
        self.assertEqual(probe.report["checks"][-3], {"name": "bulk index overwrite denied", "status": 403, "http_status": 403})

    def test_direct_overwrite_http_400_is_not_an_authorization_success(self):
        probe = self.probe(overwrite_response=(400, {"error": {"type": "illegal_argument_exception"}}))
        with self.assertRaisesRegex(RuntimeError, "index overwrite denied: expected 403, got 400"):
            probe.negative_checks(FAKE_KEY)
        self.assertFalse(any(call.args[1] == "/_bulk" for call in probe.request.call_args_list))

    def test_direct_overwrite_403_requires_security_exception(self):
        probe = self.probe(overwrite_response=(403, {"error": {"type": "cluster_block_exception"}}))
        with self.assertRaisesRegex(AssertionError, "index overwrite denied"):
            probe.negative_checks(FAKE_KEY)

    def test_bulk_http_200_with_item_authorization_denial_is_accepted(self):
        response = {"errors": True, "items": [{"index": {"status": 403, **security_error()}}]}
        probe = self.probe(bulk_response=(200, response))
        probe.negative_checks(FAKE_KEY)
        self.assertIn({"name": "bulk index overwrite denied", "status": 403, "http_status": 200}, probe.report["checks"])

    def test_bulk_outer_validation_or_other_failures_do_not_count_as_denial(self):
        for status, error_type in ((400, "illegal_argument_exception"), (401, "security_exception"),
                                   (404, "index_not_found_exception"), (500, "exception"),
                                   (403, "cluster_block_exception")):
            with self.subTest(status=status, error_type=error_type):
                probe = self.probe(bulk_response=(status, {"error": {"type": error_type}}))
                with self.assertRaises(AssertionError):
                    probe.negative_checks(FAKE_KEY)

    def test_bulk_item_validation_or_other_failures_do_not_count_as_denial(self):
        for status, error_type in ((400, "illegal_argument_exception"), (401, "security_exception"),
                                   (409, "version_conflict_engine_exception"), (429, "es_rejected_execution_exception"),
                                   (500, "exception"), (403, "cluster_block_exception")):
            with self.subTest(status=status, error_type=error_type):
                response = {"errors": True, "items": [{"index": {"status": status, "error": {"type": error_type}}}]}
                probe = self.probe(bulk_response=(200, response))
                with self.assertRaises(AssertionError):
                    probe.negative_checks(FAKE_KEY)

    def test_successful_or_mixed_bulk_result_cannot_pass(self):
        denied = {"index": {"status": 403, **security_error()}}
        for response in ({"errors": False, "items": [{"index": {"status": 200}}]},
                         {"errors": True, "items": []},
                         {"errors": True, "items": [denied, {"index": {"status": 200}}]}):
            with self.subTest(response=response):
                probe = self.probe(bulk_response=(200, response))
                with self.assertRaises(AssertionError):
                    probe.negative_checks(FAKE_KEY)

    def test_denied_requests_must_leave_original_document_unchanged(self):
        probe = self.probe(changed_original=True)
        with self.assertRaises(AssertionError):
            probe.negative_checks(FAKE_KEY)


if __name__ == "__main__":
    unittest.main()
