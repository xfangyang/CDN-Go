"""M0-11B: reject damaged/incomplete offline kits before deployment."""
import importlib.util
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tarfile
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().parents[2] / "bench/package-local.py"
SPEC = importlib.util.spec_from_file_location("bench_package", SCRIPT)
PACKAGE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(PACKAGE)


class BenchPackageTest(unittest.TestCase):
    def test_m011b_bundled_verifier_does_not_write_pycache_into_checked_kit(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "edge/bench").mkdir(parents=True)
            (root / "edge/build").mkdir()
            script = root / "edge/bench/package-local.py"
            shutil.copyfile(SCRIPT, script)
            for name in ("runtime.py", "fetch.py"):
                shutil.copyfile(SCRIPT.parent.parent / "build" / name, root / "edge/build" / name)
            PACKAGE.write_checksums(root)
            result = subprocess.run([sys.executable, str(script), "--verify", str(root)],
                                    capture_output=True, text=True, check=True,
                                    env={**os.environ, "PYTHONDONTWRITEBYTECODE": ""})
            self.assertIn("SHA256 inventory verified", result.stdout)
            self.assertFalse(any(root.rglob("__pycache__")))

    def test_m011b_wrong_bytecode_helper_stops_before_docker(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            wrapper = root / "build-wrk.sh"
            shutil.copyfile(SCRIPT.parent / "build-wrk.sh", wrapper)
            (root / "versions.lock").write_text(json.dumps({"wrk": {"bytecode_build": {
                "helper": "helper.c", "sha256": "0" * 64}}}))
            (root / "helper.c").write_text("fake wrong helper")
            source = root / "fake-source.tar.gz"
            source.write_bytes(b"fake source")
            (root / "output").mkdir()
            marker = root / "docker-was-called"
            docker = root / "docker"
            docker.write_text(f"#!/bin/sh\ntouch {marker}\n")
            docker.chmod(0o755)
            result = subprocess.run(["sh", str(wrapper), "--execute", "sha256:" + "0" * 64,
                                     str(source), str(root / "output")], capture_output=True, text=True,
                                    env={**os.environ, "PATH": str(root) + os.pathsep + os.environ["PATH"]})
            self.assertNotEqual(0, result.returncode)
            self.assertIn("helper SHA256 mismatch", result.stderr)
            self.assertFalse(marker.exists())

    def test_m011b_preview_never_needs_docker_or_creates_output(self):
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "uncreated"
            result = subprocess.run([sys.executable, str(SCRIPT), "--output", str(output)],
                                    capture_output=True, text=True, check=True, env={"PATH": ""})
            self.assertIn("PLAN ONLY", result.stdout)
            self.assertFalse(output.exists())

    def test_m011b_rejects_corruption_missing_and_unlisted_files(self):
        for problem in ("corrupt", "missing", "unlisted"):
            with self.subTest(problem=problem), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                binary = root / "wrk"
                binary.write_bytes(b"fake test executable")
                PACKAGE.write_checksums(root)
                self.assertEqual(1, len(PACKAGE.verify(root)))
                if problem == "corrupt":
                    binary.write_bytes(b"damaged")
                elif problem == "missing":
                    binary.unlink()
                else:
                    (root / "untracked.conf").write_text("fake extra configuration")
                with self.assertRaisesRegex(RuntimeError, "SHA256 mismatch|Incomplete"):
                    PACKAGE.verify(root)

    def test_m011b_rejects_traversal_duplicate_empty_and_symlink_inventories(self):
        for problem in ("traversal", "absolute", "duplicate", "empty", "symlink"):
            with self.subTest(problem=problem), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                binary = root / "wrk"
                binary.write_bytes(b"fake test executable")
                PACKAGE.write_checksums(root)
                checksum = root / "SHA256SUMS"
                line = checksum.read_text()
                if problem == "traversal":
                    checksum.write_text(line.replace("  wrk", "  ../wrk"))
                elif problem == "absolute":
                    checksum.write_text(line.replace("  wrk", "  /wrk"))
                elif problem == "duplicate":
                    checksum.write_text(line * 2)
                elif problem == "empty":
                    checksum.write_text("")
                else:
                    binary.rename(root / "actual-wrk")
                    binary.symlink_to("actual-wrk")
                with self.assertRaises(RuntimeError):
                    PACKAGE.verify(root)

    def test_m011b_archive_keeps_permissions_and_hashes_with_stable_bytes(self):
        with tempfile.TemporaryDirectory() as directory:
            roots = [Path(directory) / name for name in ("first", "second")]
            for root in roots:
                root.mkdir()
                (root / "wrk").write_bytes(b"fake test executable")
                (root / "wrk").chmod(0o755)
                (root / "origin.conf.in").write_text("fake configuration")
                PACKAGE.write_checksums(root)
            archives = [PACKAGE.archive(root, 1234567890) for root in roots]
            self.assertEqual(PACKAGE.digest(archives[0]), PACKAGE.digest(archives[1]))
            with tarfile.open(archives[0]) as bundle:
                self.assertEqual(0o755, bundle.getmember("M0-11B/wrk").mode)
                self.assertEqual(0o644, bundle.getmember("M0-11B/origin.conf.in").mode)
                self.assertEqual(1234567890, bundle.getmember("M0-11B/wrk").mtime)
            with self.assertRaises(FileExistsError):
                PACKAGE.archive(roots[0], 1234567890)


if __name__ == "__main__":
    unittest.main()
