"""M0-12: reject changed/missing locks, floating images and cached image drift."""
import hashlib
import importlib.util
import tempfile
import unittest
import os
import subprocess
import copy
from pathlib import Path


def module(name):
    spec = importlib.util.spec_from_file_location(name, Path(__file__).resolve().parents[1] / (name + '.py'))
    result = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(result)
    return result


versions = module('check-versions')
images = module('check-test-images')


class VersionLocks(unittest.TestCase):
    def test_m302_agent_only_uses_the_reviewed_sibling_module(self):
        valid = {'Module': {'Path': 'cdn-go/agent'}, 'Go': '1.26.4',
                 'Require': [{'Path': 'cdn-go', 'Version': 'v0.0.0'}],
                 'Replace': [{'Old': {'Path': 'cdn-go'}, 'New': {'Path': '../backend'}}]}
        versions.verify_agent_module(valid, '1.26.4')
        for field, value in [('Go', '1.26.3'), ('Replace', []),
                             ('Replace', [{'Old': {'Path': 'cdn-go'}, 'New': {'Path': '/unreviewed'}}]),
                             ('Require', [{'Path': 'cdn-go', 'Version': 'latest'}])]:
            with self.subTest(field=field), self.assertRaises(ValueError):
                changed = copy.deepcopy(valid)
                changed[field] = value
                versions.verify_agent_module(changed, '1.26.4')

    def test_m012_changed_or_missing_input_fails(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            expected = {'input': hashlib.sha256(b'verified').hexdigest()}
            with self.assertRaisesRegex(ValueError, 'missing'):
                versions.verify_files(root, expected)
            (root / 'input').write_bytes(b'verified')
            versions.verify_files(root, expected)
            (root / 'input').write_bytes(b'drift')
            with self.assertRaisesRegex(ValueError, 'changed'):
                versions.verify_files(root, expected)

    def test_m012_floating_or_incomplete_image_fails(self):
        digest = 'sha256:' + 'a' * 64
        image = {'tag': '17.11-alpine', 'index': digest, 'platforms': {'amd64': digest, 'arm64': digest}}
        versions.verify_images({'postgres': image})
        for field, value in [('tag', 'latest'), ('index', '17-alpine'), ('platforms', {'amd64': digest})]:
            with self.subTest(field=field), self.assertRaises(ValueError):
                versions.verify_images({'postgres': dict(image, **{field: value})})

    def test_m012_wrong_cached_ryuk_digest_fails(self):
        digest = 'sha256:' + 'b' * 64
        images.verify_metadata({'RepoDigests': ['testcontainers/ryuk@' + digest]}, 'testcontainers/ryuk', digest)
        for metadata in [{}, {'RepoDigests': ['testcontainers/ryuk@sha256:' + 'c' * 64]}]:
            with self.subTest(metadata=metadata), self.assertRaisesRegex(ValueError, 'without replacement'):
                images.verify_metadata(metadata, 'testcontainers/ryuk', digest)

    def test_m012_fixture_must_equal_reviewed_version_and_digest(self):
        reference = 'postgres:17.11-alpine@sha256:' + 'a' * 64
        locked = {'library/postgres': {'reference': reference}}
        versions.verify_fixture_images('Image: "' + reference + '"', locked, 'test')
        for bad in ['postgres:17-alpine', reference.replace('17.11', '99.99'),
                    reference.replace('a' * 64, 'b' * 64), 'postgres:99.99-alpine@sha256:unreviewed']:
            with self.subTest(image=bad), self.assertRaisesRegex(ValueError, 'unreviewed'):
                versions.verify_fixture_images('Image: "' + bad + '"', locked, 'test')

    def test_m012_legacy_installation_cannot_run_floating_installers(self):
        root = Path(__file__).resolve().parents[2]
        paths = ['backend/scripts/' + name for name in [
            'env/install_unix_prod.sh', 'deploy/pm2_service.sh', 'deploy/sse/build-local-docker-image.sh',
            'docker/full_deploy.sh', 'docker/libs_only.sh']]
        paths.append('frontend/admin/vue-vben/scripts/deploy/build-local-docker-image.sh')
        for name in paths:
            result = subprocess.run(['bash', str(root / name)],
                                    capture_output=True, text=True, check=False)
            self.assertEqual(result.returncode, 1)
            self.assertIn('entry is retired', result.stderr)
        with tempfile.TemporaryDirectory() as directory:
            make = Path(directory) / 'make'
            make.write_text('#!/bin/sh\nprintf "%s\\n" "$@"\n')
            make.chmod(0o755)
            result = subprocess.run(['bash', str(root / 'backend/scripts/env/install_unix_dev.sh')],
                                    env=dict(os.environ, PATH=directory + ':' + os.environ['PATH']),
                                    capture_output=True, text=True, check=True)
            self.assertEqual(result.stdout.splitlines(), ['-C', str(root), 'tools'])


if __name__ == '__main__':
    unittest.main()
