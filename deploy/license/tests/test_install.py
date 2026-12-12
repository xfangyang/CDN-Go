"""M1-09 contracts: no root operations, package installation or network access."""
import argparse
import base64
import contextlib
import hashlib
import importlib.util
import io
import json
import os
import shutil
import struct
import tarfile
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch
from unittest.mock import Mock

SPEC = importlib.util.spec_from_file_location('license_install', Path(__file__).resolve().parents[1] / 'install.py')
installer = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(installer)


class FixtureHost:
    def __init__(self, stop_at=None):
        self.calls = []
        self.stop_at = stop_at

    def event(self, name):
        self.calls.append(name)
        if self.stop_at == name:
            raise ValueError('TEST ONLY injected failure')
        if self.stop_at == 'interrupt' and name == 'bootstrap':
            raise InterruptedError('TEST ONLY interruption')

    def preflight(self, root, _listen):
        self.event('preflight')
        installer.need(not root.exists(), 'existing or interrupted installation detected; overwrite refused')

    def packages(self, system, directory, meta):
        self.event('packages:' + system)
        self.meta = meta

    def users(self):
        self.event('users')

    def own(self, _path, _user, recursive=False):
        pass

    def units(self, root, pg):
        self.event('units')
        self.rendered_units = {}
        for name in installer.UNITS:
            self.rendered_units[name] = installer.render((installer.HERE / (name + '.service')).read_text(),
                                                        {'ROOT': str(root), 'POSTGRES_BIN': str(pg)})

    def initialize_database(self, root, pg, password):
        self.event('database')

    def bootstrap(self, root, env):
        self.event('bootstrap')
        self.environment = env
        installer.private_write(Path(env['CDN_LICENSE_INITIAL_ADMIN_FILE']), 'TEST ONLY credential')

    def start(self, name):
        self.event('start:' + name)

    def stop(self, name):
        self.event('stop:' + name)

    def health(self, url, ca):
        self.event('health')

    def enable(self):
        self.event('enable')

    def disable(self):
        self.event('disable')


class InstallTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix='test-only-m109-')
        self.addCleanup(self.temp.cleanup)
        self.base = Path(self.temp.name).resolve()
        self.key = self.base / 'test-only-ed25519.pem'
        self.public = self.base / 'test-only-public.pem'
        installer.command(['openssl', 'genpkey', '-algorithm', 'Ed25519', '-out', self.key])
        self.public.write_bytes(installer.command(['openssl', 'pkey', '-in', self.key, '-pubout']))
        self.cert, self.tls = self.base / 'test-only-cert.pem', self.base / 'test-only-tls.pem'
        installer.command(['openssl', 'req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-days', '2',
                           '-keyout', self.tls, '-out', self.cert, '-subj', '/CN=license.test.invalid',
                           '-addext', 'subjectAltName=DNS:license.test.invalid'])
        os.chmod(self.tls, 0o600)
        self.files = self.base / 'files'
        self.files.mkdir()
        self.binary = self.files / 'cdn-license'
        elf = bytearray(120)
        elf[:6] = b'\x7fELF\x02\x01'
        struct.pack_into('<H', elf, 18, 62)
        struct.pack_into('<Q', elf, 32, 64)
        struct.pack_into('<HH', elf, 54, 56, 1)
        self.binary.write_bytes(elf)
        self.options = argparse.Namespace(root=str(self.base / 'installation'), version='TEST-ONLY-M1-09',
                                          files=self.files, manifest=self.base / 'signed.json', public_key=self.public,
                                          public_key_sha256=installer.digest(self.public), url='https://license.test.invalid',
                                          cert=self.cert, tls_key=self.tls, ca=self.cert, listen='0.0.0.0:443')

    def bundle(self, system, edit=None, unsafe=None):
        family = installer.LOCK['systems'][system]['family']
        core = (['postgresql-17', 'postgresql-client-17', 'redis-server', 'redis-tools'] if family == 'deb' else
                ['postgresql17-server', 'postgresql17', 'postgresql17-libs', 'redis'])
        meta = {'schema': 1, 'system': system, 'architecture': 'amd64', 'postgres': installer.LOCK['postgres'],
                'redis': installer.LOCK['redis'], 'packages': []}
        content = {}
        for name in core:
            filename = name + '.' + family
            raw = ('TEST ONLY inert native package ' + name).encode()
            content[filename] = raw
            version = installer.LOCK['postgres'] if name.startswith('postgresql') else installer.LOCK['redis']
            meta['packages'].append({'name': name, 'version': version + '-test-only', 'file': filename,
                                     'sha256': hashlib.sha256(raw).hexdigest()})
        if edit:
            edit(meta)
        content['packages.json'] = json.dumps(meta).encode()
        filename = 'license-dependencies-' + system.replace(':', '-') + '-amd64.tar.gz'
        archive = self.files / filename
        with tarfile.open(archive, 'w:gz') as tar:
            for name, raw in content.items():
                info = tarfile.TarInfo(name)
                info.size = len(raw)
                tar.addfile(info, io.BytesIO(raw))
            if unsafe:
                tar.addfile(unsafe)
        self.sign([self.binary, archive])
        return meta

    def sign(self, files):
        manifest = {'schema': 'v1', 'version': self.options.version, 'channel': 'trial',
                    'published_at': '2026-10-16T00:00:00Z', 'minimum_upgrade_version': '0.0.0',
                    'files': [{'name': f.name, 'sha256': installer.digest(f), 'size': f.stat().st_size} for f in files]}
        message = self.base / 'message'
        message.write_bytes(b'cdn-go-release-manifest-v1\n' + json.dumps(manifest, sort_keys=True, separators=(',', ':')).encode())
        signature = installer.command(['openssl', 'pkeyutl', '-sign', '-inkey', self.key, '-rawin', '-in', message])
        self.options.manifest.write_text(json.dumps({'manifest': manifest, 'signature': base64.urlsafe_b64encode(signature).decode().rstrip('=')}))

    def run_install(self, system='ubuntu:24.04', host=None):
        host = host or FixtureHost()
        with patch.object(installer, 'parse_system', return_value=system), contextlib.redirect_stdout(io.StringIO()) as output:
            installer.install(self.options, host)
        return host, output.getvalue()

    def test_M109_six_systems_layout_units_secrets_and_repeat_refusal(self):
        for index, system in enumerate(installer.LOCK['systems']):
            with self.subTest(system=system):
                self.options.root = str(self.base / ('installation-' + str(index)))
                self.bundle(system)
                host, output = self.run_install(system)
                root = Path(self.options.root)
                self.assertEqual(json.loads((root / 'license-install-state.json').read_text())['state'], 'installed')
                self.assertLess(host.calls.index('bootstrap'), host.calls.index('start:cdn-license-api'))
                self.assertLess(host.calls.index('health'), host.calls.index('enable'))
                self.assertIn('/seller/login', output)
                for name in ('license-data.json', 'license-signing.pem', 'license-release.pem', 'license-tls.pem', 'initial-license-admin.txt'):
                    file = root / 'conf/license-keys' / name
                    self.assertEqual(file.stat().st_mode & 0o777, 0o600)
                    self.assertNotIn(file.read_text().strip(), output)
                self.assertEqual((root / 'conf/license.env').stat().st_mode & 0o777, 0o600)
                self.assertNotIn(host.environment['CDN_LICENSE_DATABASE_DSN'], output)
                self.assertNotEqual((root / 'conf/license-keys/license-signing.pem').read_bytes(),
                                    (root / 'conf/license-keys/license-release.pem').read_bytes())
                self.assertIn(' api --conf ', host.rendered_units['cdn-license-api'])
                self.assertIn(' task --conf ', host.rendered_units['cdn-license-task'])
                self.assertNotIn('CAP_NET_BIND_SERVICE', host.rendered_units['cdn-license-task'])
                self.assertNotIn('cdn-master', ''.join(host.rendered_units.values()))
                before = {str(f): installer.digest(f) for f in root.rglob('*') if f.is_file()}
                with self.assertRaisesRegex(ValueError, 'overwrite refused'):
                    self.run_install(system)
                self.assertEqual(before, {str(f): installer.digest(f) for f in root.rglob('*') if f.is_file()})

    def test_M109_signature_and_checksum_fail_before_mutation(self):
        self.bundle('ubuntu:24.04')
        signed = json.loads(self.options.manifest.read_text())
        signed['manifest']['channel'] = 'stable'
        self.options.manifest.write_text(json.dumps(signed))
        with self.assertRaisesRegex(ValueError, 'command failed: openssl'):
            self.run_install()
        self.assertFalse(Path(self.options.root).exists())
        self.bundle('ubuntu:24.04')
        self.binary.write_bytes(b'TEST ONLY tampered binary')
        with self.assertRaisesRegex(ValueError, 'SHA-256 or size mismatch'):
            self.run_install()
        self.assertFalse(Path(self.options.root).exists())

    def test_M109_trust_anchor_pinning(self):
        self.bundle('ubuntu:24.04')
        self.options.public_key_sha256 = '0' * 64
        with self.assertRaisesRegex(ValueError, 'trusted public key'):
            self.run_install()
        self.assertFalse(Path(self.options.root).exists())

    def test_M109_architecture_and_locked_dependencies(self):
        self.bundle('ubuntu:24.04', lambda m: m.update(redis='8.0.0'))
        with self.assertRaisesRegex(ValueError, 'locked server version'):
            self.run_install()
        self.bundle('ubuntu:24.04')
        with self.binary.open('r+b') as stream:
            stream.seek(18)
            stream.write(struct.pack('<H', 183))
        self.sign(list(self.files.iterdir()))
        with self.assertRaisesRegex(ValueError, 'amd64 ELF'):
            self.run_install()
        self.assertFalse(Path(self.options.root).exists())

    def test_M109_tar_traversal_and_symlink_denied(self):
        for name, kind in (('../escape', tarfile.REGTYPE), ('link', tarfile.SYMTYPE)):
            with self.subTest(name=name):
                info = tarfile.TarInfo(name)
                info.type = kind
                info.linkname = '/etc/passwd'
                self.bundle('ubuntu:24.04', unsafe=info)
                with self.assertRaisesRegex(ValueError, 'unsafe or duplicate'):
                    self.run_install()
                self.assertFalse(Path(self.options.root).exists())

    def test_M109_migration_failure_and_interruption_preserve_data_stop_services(self):
        self.bundle('ubuntu:24.04')
        for index, point in enumerate(('bootstrap', 'interrupt', 'health', 'enable')):
            self.options.root = str(self.base / ('failed-' + str(index)))
            host = FixtureHost(point)
            with self.assertRaises((ValueError, InterruptedError)):
                self.run_install(host=host)
            root = Path(self.options.root)
            self.assertEqual(json.loads((root / 'license-install-state.json').read_text())['state'], 'failed')
            self.assertTrue((root / 'conf/license-keys/license-data.json').is_file())
            self.assertIn('stop:cdn-license-postgres', host.calls)
            if point == 'enable':
                self.assertIn('disable', host.calls)
            else:
                self.assertNotIn('enable', host.calls)
            with self.assertRaisesRegex(ValueError, 'overwrite refused'):
                self.run_install()

    def test_M109_plaintext_url_and_tls_mismatch_denied(self):
        self.bundle('ubuntu:24.04')
        for url in ('http://license.test.invalid', 'https://user:password@license.test.invalid',
                    'https://license.test.invalid?token=TEST-ONLY', 'https://license.test.invalid/path'):
            self.options.url = url
            with self.assertRaisesRegex(ValueError, 'HTTPS origin'):
                self.run_install()
        self.options.url = 'https://wrong.test.invalid'
        with self.assertRaisesRegex(ValueError, 'does not match the license URL host'):
            self.run_install()
        self.assertFalse(Path(self.options.root).exists())

    def test_M109_system_detection_and_root_safety(self):
        path = self.base / 'os-release'
        for key in installer.LOCK['systems']:
            name, version = key.split(':')
            path.write_text('ID="' + name + '"\nVERSION_ID="' + version + '"\n')
            self.assertEqual(installer.parse_system(path), key)
        path.write_text('ID=ubuntu\nVERSION_ID=20.04\n')
        with self.assertRaisesRegex(ValueError, 'unsupported'):
            installer.parse_system(path)
        for root in ('/', '/opt', '/tmp', 'relative', '/opt/../etc', '/opt/unsafe%value'):
            with self.assertRaisesRegex(ValueError, 'unsafe'):
                installer.safe_root(root)
        link = self.base / 'linked'
        link.symlink_to(self.files, target_is_directory=True)
        with self.assertRaisesRegex(ValueError, 'symlinks'):
            installer.safe_root(str(link / 'nested'))

    def test_M109_master_and_other_root_installations_refused(self):
        units, default = self.base / 'units', self.base / 'default'
        units.mkdir()
        (default / 'bin').mkdir(parents=True)
        (default / 'bin/cdn-master').write_text('TEST ONLY master marker')
        with self.assertRaisesRegex(ValueError, 'mixed installation refused'):
            installer.refuse_existing(Path(self.options.root), [units], default)
        (default / 'bin/cdn-master').unlink()
        for name in ('cdn-master-api.service', 'cdn-license-task.service'):
            marker = units / name
            marker.write_text('TEST ONLY existing unit')
            with self.assertRaisesRegex(ValueError, 'existing service'):
                installer.refuse_existing(Path(self.options.root), [units], default)
            marker.unlink()

    def test_M109_actual_native_package_branches_are_offline_and_exact(self):
        for system in installer.LOCK['systems']:
            with self.subTest(system=system):
                meta = self.bundle(system)
                family = installer.LOCK['systems'][system]['family']
                calls = []
                def fake_command(args, **_kwargs):
                    calls.append(list(map(str, args)))
                    if args[0] == 'dpkg-deb':
                        return ('Package: postgresql-17\nVersion: ' + installer.LOCK['postgres'] + '-test-only\nArchitecture: amd64\n').encode()
                    if args[0] == 'rpm':
                        return ('postgresql17-server\n' + installer.LOCK['postgres'] + '-test-only\nx86_64').encode()
                    if str(args[0]).endswith('/postgres'):
                        return ('postgres (PostgreSQL) ' + installer.LOCK['postgres'] + '\n').encode()
                    if str(args[0]).endswith('/redis-server'):
                        return ('Redis server v=' + installer.LOCK['redis'] + ' TEST ONLY').encode()
                    return b''
                # One actual metadata query per branch; the full inventory is checked separately.
                meta['packages'] = meta['packages'][:1]
                with patch.object(installer, 'command', side_effect=fake_command), patch.object(installer.Host, 'prevent_default_cluster'):
                    installer.Host().packages(system, self.files, meta)
                install_call = next(c for c in calls if c[0] in ('apt-get', 'dnf'))
                self.assertIn('--no-download' if family == 'deb' else '--disablerepo=*', install_call)
                self.assertFalse(any('upgrade' in c for c in calls))
                self.assertIn(str(self.files / meta['packages'][0]['file']), install_call)
                self.assertTrue(any(c[:2] == ['systemctl', 'mask'] for c in calls))

    def test_M109_incorrect_native_identity_stops_before_package_install(self):
        meta = self.bundle('ubuntu:24.04')
        with patch.object(installer, 'command', return_value=b'Package: wrong\nVersion: 1\nArchitecture: arm64\n') as calls:
            with self.assertRaisesRegex(ValueError, 'identity mismatch'):
                installer.Host().packages('ubuntu:24.04', self.files, meta)
        self.assertEqual(calls.call_count, 1)

    def test_M109_debian_metadata_order_and_vendor_version_suffix(self):
        meta = self.bundle('ubuntu:24.04')
        meta['packages'] = meta['packages'][:1]
        def fake_command(args, **_kwargs):
            if args[0] == 'dpkg-deb':
                # dpkg-deb emits fields in control-file order, not argument order.
                return ('Architecture: amd64\nVersion: ' + installer.LOCK['postgres'] + '-test-only\nPackage: postgresql-17\n').encode()
            if str(args[0]).endswith('/postgres'):
                return ('postgres (PostgreSQL) ' + installer.LOCK['postgres'] + ' (Ubuntu TEST ONLY)\n').encode()
            if str(args[0]).endswith('/redis-server'):
                return ('Redis server v=' + installer.LOCK['redis'] + ' TEST ONLY').encode()
            return b''
        with patch.object(installer, 'command', side_effect=fake_command), patch.object(installer.Host, 'prevent_default_cluster'):
            installer.Host().packages('ubuntu:24.04', self.files, meta)

    def test_M109_child_failures_preserve_cause_without_disclosing_output(self):
        result = installer.subprocess.CompletedProcess(['TEST ONLY command'], 37,
                                                      b'TEST ONLY sensitive stdout', b'TEST ONLY sensitive stderr')
        with patch.object(installer.subprocess, 'run', return_value=result):
            with self.assertRaisesRegex(ValueError, 'exit 37') as failed:
                installer.command(['test-only-command'])
        cause = failed.exception.__cause__
        self.assertEqual(cause.returncode, 37)
        self.assertEqual(cause.stderr, result.stderr)
        self.assertNotIn('sensitive', str(failed.exception))
        self.bundle('ubuntu:24.04')
        host = FixtureHost('bootstrap')
        host.stop = Mock(side_effect=ValueError('TEST ONLY cleanup failure'))
        with contextlib.redirect_stderr(io.StringIO()), self.assertRaises(installer.InstallationFailure) as failed:
            self.run_install(host=host)
        self.assertEqual(len(failed.exception.cleanup_errors), 2)
        self.assertIn('TEST ONLY injected failure', str(failed.exception.__cause__))
        self.assertEqual(json.loads((Path(self.options.root) / 'license-install-state.json').read_text())['state'], 'failed')

    def test_M109_copy_size_is_bounded_while_reading(self):
        source, target = self.base / 'growing-input', self.base / 'bounded-output'
        source.write_bytes(b'TEST ONLY oversized input' * 1024)
        with self.assertRaisesRegex(ValueError, 'size limit'):
            installer.copy_bounded(source, target, 16)
        self.assertLessEqual(target.stat().st_size, 16)
        source.write_bytes(b'TEST ONLY')
        target.unlink()
        installer.copy_bounded(source, target, 9)
        self.assertEqual(target.read_bytes(), source.read_bytes())

    def test_M109_currently_valid_certificate_has_no_invented_minimum_lifetime(self):
        self.bundle('ubuntu:24.04')
        installer.command(['openssl', 'req', '-x509', '-new', '-key', self.tls, '-days', '1',
                           '-out', self.cert, '-subj', '/CN=license.test.invalid',
                           '-addext', 'subjectAltName=DNS:license.test.invalid'])
        self.run_install()

    def test_M109_trial_packager_roundtrip_and_no_private_material(self):
        self.bundle('ubuntu:24.04')
        packages = self.base / 'packages'
        installer.extract_dependencies(next(self.files.glob('*.tar.gz')), packages, 'ubuntu:24.04')
        output = self.base / 'trial-package'
        script = installer.HERE / 'package.py'
        args = ['python3', script, '--version', self.options.version, '--system', 'ubuntu:24.04',
                '--binary', self.binary, '--packages', packages, '--signing-key', self.key,
                '--published-at', '2026-10-16T00:00:00Z', '--output', output]
        raw = installer.command(args)
        self.assertIn(b'Trial package prepared', raw)
        self.assertNotIn(self.key.read_bytes(), raw)
        self.assertEqual({p.name for p in output.iterdir()}, {'cdn-license', 'manifest.json', 'release-public.pem',
                         'license-dependencies-ubuntu-24.04-amd64.tar.gz'})
        self.options.files, self.options.manifest = output, output / 'manifest.json'
        self.options.public_key = output / 'release-public.pem'
        self.options.public_key_sha256 = installer.digest(self.options.public_key)
        self.run_install()
        with self.assertRaisesRegex(ValueError, 'command failed: python3'):
            installer.command(args)
        # A private file accidentally placed among dependency inputs must stop packaging.
        shutil.copyfile(self.key, packages / 'test-only-unexpected-private.pem')
        args[-1] = self.base / 'invalid-package'
        with self.assertRaisesRegex(ValueError, 'command failed: python3'):
            installer.command(args)
        self.assertFalse(args[-1].exists())


if __name__ == '__main__':
    unittest.main()
