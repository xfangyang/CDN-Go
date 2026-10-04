"""M0-09: cache validity must prove both input identity and artifact integrity."""
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "build"))
import runtime
from fetch import digest, fetch


class CacheTest(unittest.TestCase):
    def test_m009_cache_rejects_stale_missing_and_corrupted_artifacts(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "VERSION").write_text("test\n")
            names = ["cdn-openresty-test-linux-amd64.tar.gz", "tools/injection-oracle"]
            (root / "tools").mkdir()
            for name in names:
                (root / name).write_bytes(b"fake test artifact")
            record = {"input_sha256": "input-a", "artifacts": {name: digest(root / name) for name in names}}
            (root / "cache.json").write_text(json.dumps(record))
            with patch.object(runtime, "EDGE", root), patch.object(runtime, "OUTPUT", root):
                self.assertTrue(runtime.cache_matches("input-a"))
                self.assertFalse(runtime.cache_matches("input-b"))
                (root / names[0]).write_bytes(b"corrupt")
                with self.assertRaisesRegex(RuntimeError, "SHA256 mismatch"):
                    runtime.cache_matches("input-a")
                (root / names[0]).unlink()
                self.assertFalse(runtime.cache_matches("input-a"))
                record["artifacts"] = {}
                (root / "cache.json").write_text(json.dumps(record))
                self.assertFalse(runtime.cache_matches("input-a"))

    def test_m009_bad_cached_source_is_not_replaced_or_downloaded(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "source.tar.gz").write_bytes(b"corrupt")
            item = {"file": "source.tar.gz", "url": "https://invalid.example/never-fetch", "sha256": "0" * 64}
            with self.assertRaisesRegex(RuntimeError, "cached SHA256 mismatch"):
                fetch(item, root)
            self.assertEqual(b"corrupt", (root / "source.tar.gz").read_bytes())


if __name__ == "__main__":
    unittest.main()
