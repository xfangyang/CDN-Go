"""M1-01: invalid service selection fails before starting any database."""

import pathlib
import subprocess
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[2]


class MigrationSelectionTests(unittest.TestCase):
    def test_invalid_service_is_rejected_without_docker(self):
        for args in (("--service",), ("--service", "../../other", "initial"), ("--service", "unknown", "--check")):
            with self.subTest(args=args):
                result = subprocess.run(
                    ["/bin/sh", str(ROOT / "scripts/generate-migration.sh"), *args],
                    env={"PATH": "/usr/bin:/bin"},
                    capture_output=True,
                    text=True,
                    check=False,
                    timeout=5,
                )
                self.assertEqual(2, result.returncode)
                self.assertNotIn("docker", result.stderr)


if __name__ == "__main__":
    unittest.main()
