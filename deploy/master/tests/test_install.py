"""M9-01 / §15.2: master installer contracts on a temporary root.

Keys and certificates are made with the real openssl; everything that would change
the machine goes through a fake host. No packages, services or network are used.
"""
import base64
import contextlib
import hashlib
import importlib.util
import io
import json
import os
import shutil
import stat
import subprocess
import sys
import tarfile
import tempfile
import types
import unittest
from pathlib import Path
from unittest import mock

HERE = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(HERE))
import generate  # noqa: E402
import install  # noqa: E402

CODE = 'TEST-ONLY-ACTIVATION-CODE'
VERSION = '0.0.0-test-only'


def fetch_module():
    """The Python embedded in install-master.sh, exactly as shipped."""
    script = (HERE / 'install-master.sh').read_text()
    source = script.split("<<'PYTHON'\n", 1)[1].split('\nPYTHON\n', 1)[0]
    module = types.ModuleType('fetch')
    exec(compile(source, 'install-master.sh', 'exec'), module.__dict__)
    return module


def openssl(*args, data=None):
    return subprocess.run(['openssl', *map(str, args)], input=data, stdout=subprocess.PIPE,
                          stderr=subprocess.DEVNULL, check=True).stdout


class FakeHost:
    def __init__(self, fail=None, local=True, resolving=False):
        self.calls, self.fail, self.local, self.resolving = [], fail, local, resolving
        self.environment = None
        self.activation = None

    def do(self, name, *detail):
        if name == self.fail:
            raise ValueError('TEST ONLY failure in ' + name)
        self.calls.append((name, *detail))

    def __getattr__(self, name):
        if name in ('repositories', 'packages', 'account', 'postgres', 'redis', 'wait_elasticsearch', 'start',
                    'healthy', 'remove_units', 'check_elasticsearch', 'drop_database', 'clear_redis', 'clear_elasticsearch', 'remove_account',
                    'stop_firewall_requests', 'remove_firewall'):
            return lambda *args: self.do(name)
        raise AttributeError(name)

    def own(self, path, user='cdn-master', group='cdn-master'):
        pass

    def firewall(self, root, release, master_ip):
        self.do('firewall', master_ip)

    def elasticsearch(self, root, es_dir, master_ip, password):
        self.do('elasticsearch', str(es_dir), master_ip)

    def es_request(self, root, password, method, path, body=None):
        self.do('es_request', method, path)
        return {}

    def as_master(self, root, environment, args, data=None, timeout=600):
        self.environment = environment
        if args[:2] == ['license', 'activate']:
            self.activation = data
        self.do('as_master', ' '.join(args))

    def units(self, contents):
        self.do('units', tuple(sorted(contents)))

    def resolves(self, name, ip):
        return self.resolving


class Fixture(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.temporary = Path(temporary.name)
        self.root = self.temporary / 'root'
        self.release = self.temporary / 'release'
        (self.release / 'bin').mkdir(parents=True)
        (self.release / 'bin/cdn-master').write_text('TEST ONLY')
        (self.release / 'share').mkdir()
        for name in ('install.py', 'generate.py', 'es_firewall.py'):
            shutil.copy(HERE / name, self.release / 'share' / name)
        key = self.temporary / 'seller.pem'
        openssl('genpkey', '-algorithm', 'Ed25519', '-out', key)
        openssl('pkey', '-in', key, '-pubout', '-out', self.release / 'release-public.pem')

    def options(self, *extra):
        return install.parser().parse_args([
            '--ver', VERSION, '--release-id', '7', '--license-url', 'https://license.example.invalid',
            '--master-ip', '192.0.2.10', '--admin-domain', 'admin.example.invalid',
            '--user-domain', 'user.example.invalid', '--release-dir', str(self.release),
            '--codename', 'noble', *extra])

    def run_install(self, host, *extra, code=CODE):
        output = io.StringIO()
        with mock.patch.dict(os.environ, {'CDN_ACTIVATION_CODE': code}), contextlib.redirect_stdout(output):
            result = install.install(self.options(*extra), host, self.root)
        return result, output.getvalue()

    def files(self):
        return {str(p.relative_to(self.root)): p.read_bytes() for p in sorted(self.root.rglob('*'))
                if p.is_file() and not p.is_symlink()}


class InstallTest(Fixture):
    def test_M901_installs_and_leaves_no_secret_in_output(self):
        host = FakeHost()
        result, output = self.run_install(host)
        self.assertEqual(result, 0)
        self.assertEqual(json.loads((self.root / 'conf/install.json').read_text())['state'], 'installed')
        self.assertEqual([c[1] for c in host.calls if c[0] == 'as_master'], ['migrate', 'es init', 'license activate'])
        self.assertEqual(host.activation, CODE.encode())
        secrets = json.loads((self.root / 'conf/secrets.json').read_text())
        password = (self.root / 'conf/initial-admin.txt').read_text().strip()
        for secret in [CODE, password, *secrets.values()]:
            self.assertNotIn(secret, output)
        for name in ('conf/secrets.json', 'conf/initial-admin.txt', 'conf/master.env', 'conf/jwt.key',
                     'conf/communication-ca.key', 'conf/keys/master-data.json', 'conf/keys/file-url.key',
                     'conf/keys/config-signing.pem', 'conf/keys/communication.key', 'conf/portal/tls.key',
                     'conf/es/es.key'):
            self.assertEqual(stat.S_IMODE((self.root / name).stat().st_mode), 0o600, name)
        self.assertEqual(len((self.root / 'conf/keys/file-url.key').read_bytes()), 32)
        self.assertEqual(os.readlink(self.root / 'bin/cdn-master'), str(self.release / 'bin/cdn-master'))
        self.assertIn('激活', output)
        self.assertTrue((self.root / 'uninstall-master.sh').exists())
        env = host.environment
        self.assertEqual(env['CDN_MASTER_ES_URL'], 'https://127.0.0.1:9200')
        self.assertEqual(env['CDN_MASTER_ES_NODE_URL'], 'https://192.0.2.10:9200')
        self.assertEqual(env['CDN_MASTER_COMMUNICATION_PUBLIC_URL'], 'https://192.0.2.10:18443')
        self.assertNotIn('CDN_MASTER_PORTAL_ACME_DIRECTORY', env)
        self.assertNotIn(CODE, (self.root / 'conf/master.env').read_text())

    def test_M901_whitelist_is_in_place_before_elasticsearch(self):
        host = FakeHost()
        _, output = self.run_install(host)
        names = [c[0] for c in host.calls]
        self.assertLess(names.index('firewall'), names.index('elasticsearch'))
        self.assertIn(('firewall', '192.0.2.10'), host.calls)
        env = host.environment
        self.assertEqual(env['CDN_MASTER_ES_FIREWALL_MODE'], 'MANAGED')
        self.assertEqual(env['CDN_MASTER_ES_FIREWALL_DRIVER'], str(self.root / 'firewall/es-firewall'))
        self.assertEqual(env['CDN_MASTER_ES_FIREWALL_MASTER_IPS'], '192.0.2.10')
        self.assertIn('维护白名单', output)

    def test_M901_whitelist_can_be_left_to_the_operator(self):
        host = FakeHost()
        _, output = self.run_install(host, '--no-es-firewall')
        self.assertNotIn('firewall', [c[0] for c in host.calls])
        self.assertFalse([name for name in host.environment if 'ES_FIREWALL' in name])
        self.assertIn('自行限制 9200', output)

    def test_M901_certificates_match_their_use(self):
        self.run_install(FakeHost())
        keys = self.root / 'conf/keys'
        openssl('verify', '-CAfile', keys / 'communication-ca.crt', '-verify_ip', '192.0.2.10',
                '-purpose', 'sslserver', keys / 'communication.crt')
        openssl('verify', '-CAfile', keys / 'es-ca.crt', '-verify_ip', '127.0.0.1', self.root / 'conf/es/es.crt')
        portal = openssl('x509', '-in', self.root / 'conf/portal/tls.crt', '-noout', '-text').decode()
        self.assertIn('CA:FALSE', portal)
        self.assertNotIn('CA:TRUE', portal)
        self.assertIn('DNS:admin.example.invalid, DNS:user.example.invalid', portal)
        authority = openssl('x509', '-in', keys / 'communication-ca.crt', '-noout', '-text').decode()
        self.assertIn('CA:TRUE', authority)
        self.assertIn('Certificate Sign', authority)
        self.assertEqual((self.root / 'conf/bootstrap/communication-ca.pem').read_bytes(),
                         (keys / 'communication-ca.crt').read_bytes())

    def test_M901_configuration_is_complete(self):
        self.run_install(FakeHost())
        app = self.root / 'conf/app'
        self.assertEqual(sorted(p.name for p in app.iterdir()), sorted(n + '.yaml' for n in generate.CONFIGS))
        for path in app.iterdir():
            self.assertNotRegex(path.read_text(), r'@[A-Z_]+@')
        portal = (app / 'portal.yaml').read_text()
        self.assertIn('admin_domain: "admin.example.invalid"', portal)
        self.assertIn('address: ":18443"', portal)
        self.assertIn('      -----BEGIN PRIVATE KEY-----\n', (app / 'auth.yaml').read_text())
        for content in generate.units(Path('/opt/cdn-go')).values():
            self.assertNotIn('@ROOT@', content)
            self.assertIn('User=cdn-master', content)

    def test_M901_repeated_install_changes_nothing(self):
        self.run_install(FakeHost())
        before = self.files()
        host = FakeHost()
        result, output = self.run_install(host)
        self.assertEqual((result, host.calls), (0, []))
        self.assertIn('已经安装', output)
        self.assertEqual(self.files(), before)

    def test_M901_resumes_with_the_same_keys(self):
        with self.assertRaises(ValueError):
            self.run_install(FakeHost(fail='start'))
        self.assertEqual(json.loads((self.root / 'conf/install.json').read_text())['state'], 'installing')
        before = self.files()
        result, _ = self.run_install(FakeHost())
        self.assertEqual(result, 0)
        after = self.files()
        for name in before:
            if name.startswith(('conf/keys/', 'conf/es/', 'conf/portal/')) or name in ('conf/secrets.json', 'conf/initial-admin.txt'):
                self.assertEqual(after[name], before[name], name)
        with self.assertRaisesRegex(ValueError, '不一致|另一个版本|已经'):
            (self.root / 'conf/install.json').write_text(json.dumps(
                {**json.loads(after['conf/install.json']), 'state': 'installing'}))
            self.run_install(FakeHost(), '--master-ip', '192.0.2.11')

    def test_M901_activation_failure_keeps_the_installation(self):
        class Refused(FakeHost):
            def as_master(self, root, environment, args, data=None, timeout=600):
                if args[0] == 'license':
                    raise ValueError('TEST ONLY rejected')
                super().as_master(root, environment, args, data, timeout)
        result, output = self.run_install(Refused())
        self.assertEqual(result, 0)
        self.assertIn('未激活', output)

    def test_M901_certificate_order_only_for_resolving_domains(self):
        host = FakeHost(resolving=True)
        self.run_install(host)
        self.assertEqual(host.environment['CDN_MASTER_PORTAL_ACME_DIRECTORY'], generate.ACME_DIRECTORY)

    def test_M901_parameters_are_checked(self):
        for extra in (['--master-ip', '127.0.0.1'], ['--admin-domain', 'user.example.invalid'],
                      ['--admin-domain', 'bad domain'], ['--comm-port', '443'], ['--es-dir', '/data'],
                      ['--license-url', 'http://license.example.invalid']):
            with self.subTest(extra=extra), self.assertRaises(ValueError):
                self.run_install(FakeHost(), *extra)
        self.assertFalse(self.root.exists())

    def test_M901_external_database(self):
        host = FakeHost()
        dsn = 'postgres://TEST-ONLY@db.example.invalid/cdn?sslmode=verify-full'
        self.run_install(host, '--pg-dsn', dsn)
        self.assertNotIn('postgres', [c[0] for c in host.calls])
        self.assertEqual(host.environment['CDN_MASTER_DATABASE_DSN'], dsn)


class ExternalElasticsearchTest(Fixture):
    PASSWORD = 'TEST-ONLY-es-password'

    def external(self, *extra, url='https://es.example.invalid:9200'):
        ca = self.temporary / 'external-ca.pem'
        if not ca.exists():
            openssl('req', '-x509', '-newkey', 'ec', '-pkeyopt', 'ec_paramgen_curve:P-256', '-nodes',
                    '-keyout', self.temporary / 'external-ca.key', '-out', ca, '-subj', '/CN=TEST ONLY', '-days', '1')
        return ['--no-es', '--es-url', url, '--es-user', 'cdn_external', '--es-ca', str(ca), *extra]

    def install_external(self, host, arguments, password=PASSWORD):
        with mock.patch.dict(os.environ, {'CDN_ES_PASSWORD': password}), \
                mock.patch.object(install.getpass, 'getpass', side_effect=EOFError):
            return self.run_install(host, *arguments)

    def test_M901_external_elasticsearch(self):
        host = FakeHost()
        result, output = self.install_external(host, self.external())
        self.assertEqual(result, 0)
        names = [c[0] for c in host.calls]
        # The account is checked before anything is installed; nothing local is set up for it.
        self.assertLess(names.index('check_elasticsearch'), names.index('repositories'))
        for absent in ('elasticsearch', 'wait_elasticsearch', 'es_request', 'firewall'):
            self.assertNotIn(absent, names)
        env = host.environment
        self.assertEqual((env['CDN_MASTER_ES_URL'], env['CDN_MASTER_ES_USERNAME'], env['CDN_MASTER_ES_PASSWORD']),
                         ('https://es.example.invalid:9200', 'cdn_external', self.PASSWORD))
        self.assertNotIn('CDN_MASTER_ES_NODE_URL', env)
        self.assertFalse([name for name in env if 'ES_FIREWALL' in name])
        self.assertEqual(Path(env['CDN_MASTER_ES_CA_FILE']).read_bytes(),
                         (self.temporary / 'external-ca.pem').read_bytes())
        self.assertFalse((self.root / 'conf/es/es.key').exists())
        self.assertNotIn(self.PASSWORD, output)
        self.assertNotIn(self.PASSWORD, (self.root / 'conf/install.json').read_text())
        self.assertEqual(stat.S_IMODE((self.root / 'conf/es-password').stat().st_mode), 0o600)

    def test_M901_external_check_failure_leaves_nothing(self):
        host = FakeHost(fail='check_elasticsearch')
        with self.assertRaisesRegex(ValueError, 'check_elasticsearch'):
            self.install_external(host, self.external())
        self.assertFalse(self.root.exists())
        self.assertEqual(host.calls, [])

    def test_M901_external_resume_reuses_the_saved_password(self):
        with self.assertRaises(ValueError):
            self.install_external(FakeHost(fail='start'), self.external())
        host = FakeHost()
        arguments = ['--no-es', '--es-url', 'https://es.example.invalid:9200', '--es-user', 'cdn_external']
        self.assertEqual(self.install_external(host, arguments, password='')[0], 0)
        self.assertEqual(host.environment['CDN_MASTER_ES_PASSWORD'], self.PASSWORD)

    def test_M901_external_parameters_are_checked(self):
        cases = [(self.external(url='http://es.example.invalid'), '--es-url'),
                 (self.external(url='https://user@es.example.invalid'), '--es-url'),
                 (self.external(url='https://127.0.0.1:9200'), '回环'),
                 (self.external(url='https://localhost'), '回环'),
                 (['--es-url', 'https://es.example.invalid'], '--no-es'),
                 (self.external('--es-dir', '/data/es'), '--es-dir'),
                 (['--no-es', '--es-url', 'https://es.example.invalid', '--es-user', 'a'], '--es-ca'),
                 (['--no-es', '--es-url', 'https://es.example.invalid', '--es-user', 'a:b'], '--es-user'),
                 (self.external('--es-ca', str(self.temporary / 'external-ca.key')), 'PEM')]
        for arguments, message in cases:
            host = FakeHost()
            with self.subTest(message=message, arguments=arguments), self.assertRaisesRegex(ValueError, message):
                self.install_external(host, arguments)
            self.assertEqual(host.calls, [])
        with self.assertRaisesRegex(ValueError, '密码'):
            self.install_external(FakeHost(), self.external(), password='')
        self.assertFalse(self.root.exists())

    def test_M901_external_cluster_is_never_cleared(self):
        self.install_external(FakeHost(), self.external())
        host, output = FakeHost(), io.StringIO()
        options = install.parser().parse_args(['--uninstall', '--purge-data', '--yes'])
        with contextlib.redirect_stdout(output):
            self.assertEqual(install.uninstall(options, host, self.root), 0)
        self.assertEqual([c[0] for c in host.calls], ['remove_units', 'stop_firewall_requests', 'drop_database',
                                                      'clear_redis', 'remove_account'])
        self.assertIn('不删除', output.getvalue())


class ExternalAccountTest(unittest.TestCase):
    """Host.check_elasticsearch against canned answers; a live cluster is checked separately."""

    def check(self, *answers):
        replies = list(answers)

        def call(*_args):
            reply = replies.pop(0)
            if isinstance(reply, Exception):
                raise reply
            return reply
        with mock.patch.object(install, 'es_call', side_effect=call):
            install.Host().check_elasticsearch('https://es.example.invalid', '/TEST-ONLY', 'cdn_external', 'TEST ONLY')

    def test_M901_version_and_privileges(self):
        version = {'version': {'number': '9.5.4'}}
        self.check(version, {'has_all_requested': True})
        denied = install.urllib.error.HTTPError('https://es.example.invalid', 401, '', {}, None)
        cases = [(({'version': {'number': '8.19.0'}},), '需要 9'), ((version, {'has_all_requested': False}), '权限不足'),
                 ((denied,), '密码错误'), ((OSError('TEST ONLY unreachable'),), '无法连接'),
                 ((install.json.JSONDecodeError('TEST ONLY', '<html>', 0),), '无法连接'),
                 ((install.http.client.BadStatusLine('TEST ONLY'),), '无法连接')]
        for answers, message in cases:
            with self.subTest(message), self.assertRaisesRegex(ValueError, message):
                self.check(*answers)


class DownloaderExternalTest(Fixture):
    def test_M901_external_parameters_before_download(self):
        fetch = fetch_module()
        ca = self.temporary / 'external-ca.pem'
        ca.write_text('TEST ONLY')
        good = {'master_ip': '192.0.2.10', 'admin_domain': None, 'user_domain': None, 'no_es': True,
                'es_url': 'https://es.example.invalid:9200', 'es_user': 'cdn_external', 'es_ca': str(ca)}
        fetch.parameters(types.SimpleNamespace(**good), None)
        for change in ({'es_url': None}, {'es_url': 'https://<es>'}, {'es_user': None}, {'es_ca': None},
                       {'es_ca': str(ca) + '.absent'}):
            with self.subTest(change), self.assertRaises(ValueError):
                fetch.parameters(types.SimpleNamespace(**{**good, **change}), None)


class UninstallTest(Fixture):
    def remove(self, host, *extra, answer='DELETE'):
        options = install.parser().parse_args(['--uninstall', *extra])
        output = io.StringIO()
        with contextlib.redirect_stdout(output), contextlib.redirect_stderr(output):
            return install.uninstall(options, host, self.root, lambda _: answer), output.getvalue()

    def test_M901_uninstall_keeps_data_then_purges_on_request(self):
        with self.assertRaisesRegex(ValueError, '安装记录'):
            self.remove(FakeHost())
        self.run_install(FakeHost())
        (self.root / 'data/files/object').write_text('TEST ONLY')
        host = FakeHost()
        result, _ = self.remove(host)
        # The programs go, the whitelist stays while Elasticsearch runs.
        self.assertEqual((result, [c[0] for c in host.calls]), (0, ['remove_units', 'stop_firewall_requests']))
        self.assertFalse((self.root / 'bin').exists())
        for name in ('conf/keys/master-data.json', 'data/files/object', 'uninstall-master.sh', 'conf/uninstall/install.py'):
            self.assertTrue((self.root / name).exists(), name)
        with self.assertRaisesRegex(ValueError, '未确认'):
            self.remove(FakeHost(), '--purge-data', answer='yes')
        host = FakeHost()
        result, output = self.remove(host, '--purge-data')
        self.assertEqual(result, 0)
        self.assertIn('永久删除', output)
        self.assertEqual([c[0] for c in host.calls],
                         ['drop_database', 'clear_elasticsearch', 'clear_redis', 'remove_firewall', 'remove_account'])
        self.assertFalse(self.root.exists())

    def test_M901_reinstall_over_kept_data_does_not_claim_a_fresh_start(self):
        self.run_install(FakeHost())
        self.remove(FakeHost())
        host = FakeHost()
        result, output = self.run_install(host, code='')
        self.assertEqual(result, 0)
        self.assertIn('沿用卸载前保留的数据', output)
        self.assertNotIn('未激活', output)
        self.assertNotIn('首次登录必须修改', output)

    def test_M901_failed_purge_keeps_keys_for_a_retry(self):
        self.run_install(FakeHost())
        host = FakeHost(fail='clear_elasticsearch')
        result, output = self.remove(host, '--purge-data', '--yes')
        self.assertEqual(result, 1)
        self.assertNotIn('remove_firewall', [c[0] for c in host.calls])
        self.assertIn('清理 Elasticsearch', output)
        self.assertTrue((self.root / 'conf/secrets.json').exists())
        self.assertTrue((self.root / 'conf/install.json').exists())

    def test_M901_external_database_is_not_dropped(self):
        self.run_install(FakeHost(), '--pg-dsn', 'postgres://TEST-ONLY@db.example.invalid/cdn')
        host = FakeHost()
        self.remove(host, '--purge-data', '--yes')
        self.assertNotIn('drop_database', [c[0] for c in host.calls])


class RepositoryTest(unittest.TestCase):
    def test_M901_pins(self):
        listing = 'pub:-:4096:1:AAAA:\nfpr:::::::::1111:\nuid:-::::::::x:\nsub:-:4096:1:BBBB:\nfpr:::::::::2222:\n'
        self.assertEqual(install.primary_keys(listing), ['1111'])
        self.assertEqual(install.primary_keys(listing + listing), ['1111', '1111'])
        for _, fingerprint, line in install.REPOSITORIES.values():
            self.assertRegex(fingerprint, r'^[0-9A-F]{40}$')
            self.assertTrue(line.startswith('https://'))
        # Nodes ship the same Filebeat version as this Elasticsearch.
        self.assertIn('filebeat_version=' + install.ES_VERSION,
                      (HERE.parents[1] / 'scripts/s8/prepare-master.sh').read_text())

    def test_M901_elasticsearch_listens_where_it_can(self):
        local = generate.elasticsearch_config(Path('/data/es'), '192.0.2.10', True)
        self.assertIn('http.host: ["127.0.0.1", "192.0.2.10"]', local)
        self.assertIn('transport.host: 127.0.0.1', local)
        self.assertIn('http.host: "0.0.0.0"', generate.elasticsearch_config(Path('/data/es'), '192.0.2.10', False))
        self.assertEqual(generate.heap_gigabytes(8 * 1024**3), 3)
        self.assertEqual(generate.heap_gigabytes(128 * 1024**3), 16)


class FakeCenter:
    def __init__(self, signed, package, refuse_token=False):
        self.signed, self.package, self.refuse, self.requests = signed, package, refuse_token, []

    def call(self, path, token='', body=None):
        self.requests.append((path, token, body))
        if body is not None:
            if self.refuse:
                raise ValueError('TEST ONLY ACTIVATION_CODE_INVALID')
            return {'token': 'TEST-ONLY-token'}
        return {'signedManifest': self.signed}

    def download(self, path, token, target, size):
        self.requests.append((path, token, None))
        target.write_bytes(self.package)
        return hashlib.sha256(self.package).hexdigest()


class BootstrapTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.temporary = Path(temporary.name)
        self.fetch = fetch_module()
        self.key = self.temporary / 'seller.pem'
        openssl('genpkey', '-algorithm', 'Ed25519', '-out', self.key)
        self.public = openssl('pkey', '-in', self.key, '-pubout', '-outform', 'DER')
        self.script = self.temporary / 'install-master.sh'
        self.script.write_text('TEST ONLY stamped installer')
        self.root = self.temporary / 'root'
        self.root.mkdir()

    def package(self, extra=None, public=None):
        out = io.BytesIO()
        pem = openssl('pkey', '-in', self.key, '-pubout') if public is None else public
        with tarfile.open(fileobj=out, mode='w:gz') as bundle:
            members = [('bin/cdn-master', b'TEST ONLY', 0o755), ('release-public.pem', pem, 0o644),
                       ('share/install.py', b'# TEST ONLY', 0o644)]
            for name, content, mode in members:
                info = tarfile.TarInfo(name)
                info.size, info.mode = len(content), mode
                bundle.addfile(info, io.BytesIO(content))
            if extra:
                bundle.addfile(extra, io.BytesIO(b'x' * extra.size) if extra.isfile() else None)
        return out.getvalue()

    def signed(self, package, version=VERSION, key=None, **change):
        files = [('install-master.sh', self.script.read_bytes()), ('cdn-master-' + VERSION + '-linux-amd64.tar.gz', package)]
        manifest = {'schema': 'v1', 'version': version, 'channel': 'trial', 'published_at': '2026-12-24T00:00:00Z',
                    'minimum_upgrade_version': '0.0.0', 'files': [
                        {'name': n, 'sha256': hashlib.sha256(c).hexdigest(), 'size': len(c)} for n, c in files]}
        manifest.update(change)
        message = self.temporary / 'message'
        message.write_bytes(b'cdn-go-release-manifest-v1\n' +
                            json.dumps(manifest, sort_keys=True, separators=(',', ':')).encode())
        signature = openssl('pkeyutl', '-sign', '-inkey', key or self.key, '-rawin', '-in', message)
        return json.dumps({'manifest': manifest, 'signature': base64.urlsafe_b64encode(signature).decode().rstrip('=')})

    def run_fetch(self, center, code=CODE):
        options = types.SimpleNamespace(ver=VERSION, release_id='7')
        with contextlib.redirect_stdout(io.StringIO()):
            return self.fetch.fetch(options, code, center, self.public, self.script, self.root)

    def test_M901_downloads_only_what_the_signature_covers(self):
        package = self.package()
        center = FakeCenter(self.signed(package), package)
        release = self.run_fetch(center)
        self.assertEqual((release / 'bin/cdn-master').read_bytes(), b'TEST ONLY')
        self.assertEqual(stat.S_IMODE((release / 'bin/cdn-master').stat().st_mode), 0o755)
        self.assertEqual(center.requests[0][2], {'release_id': '7', 'activation_code': CODE})
        self.assertEqual([r[1] for r in center.requests], ['', 'TEST-ONLY-token', 'TEST-ONLY-token'])
        # A verified release is not downloaded again.
        again = FakeCenter('', b'')
        self.assertEqual(self.run_fetch(again), release)
        self.assertEqual(again.requests, [])

    def test_M901_bound_address_needs_no_code(self):
        package = self.package()
        center = FakeCenter(self.signed(package), package, refuse_token=True)
        self.run_fetch(center)
        self.assertEqual([r[1] for r in center.requests], ['', '', ''])

    def test_M901_refuses_anything_unverified(self):
        package = self.package()
        other = self.temporary / 'other.pem'
        openssl('genpkey', '-algorithm', 'Ed25519', '-out', other)
        link = tarfile.TarInfo('share/link')
        link.type, link.linkname = tarfile.SYMTYPE, '/etc/passwd'
        escape = tarfile.TarInfo('../escape')
        escape.size = 1
        cases = {
            'wrong key': (self.signed(package, key=other), package),
            'other version': (self.signed(package, version='9.9.9'), package),
            'changed package': (self.signed(package), package[:-1] + bytes([package[-1] ^ 1])),
            'symlink': (self.signed(self.package(link)), self.package(link)),
            'escape': (self.signed(self.package(escape)), self.package(escape)),
        }
        for name, (signed, content) in cases.items():
            with self.subTest(name), self.assertRaises(ValueError):
                self.run_fetch(FakeCenter(signed, content))
            self.assertEqual(list((self.root / 'releases').iterdir()), [], name)
        self.script.write_text('a different script')
        with self.assertRaises(ValueError):
            self.run_fetch(FakeCenter(cases['wrong key'][0], package))

    def test_M901_template_markers(self):
        template = (HERE / 'install-master.sh').read_text()
        for marker in ('@CDN_RELEASE_PUBLIC_KEY@', '@CDN_LICENSE_URL@'):
            self.assertEqual(template.count(marker), 1, marker)
        with self.assertRaisesRegex(ValueError, '模板'):
            self.fetch.main(['install-master.sh', '--ver', VERSION, '--release-id', '7'])

    def test_M901_placeholders_are_refused_before_download(self):
        options = types.SimpleNamespace(master_ip='192.0.2.10', admin_domain='admin.example.invalid', user_domain=None,
                                        no_es=False)
        self.fetch.parameters(options, None)
        for change in ({'master_ip': 'SERVER_IP'}, {'master_ip': '127.0.0.1'}, {'master_ip': None},
                       {'admin_domain': 'ADMIN_DOMAIN'}):
            with self.subTest(change), self.assertRaises(ValueError):
                self.fetch.parameters(types.SimpleNamespace(**{**vars(options), **change}), None)

    def test_M901_preflight(self):
        release = self.temporary / 'os-release'
        release.write_text('ID=ubuntu\nVERSION_ID="24.04"\n')
        units = self.temporary / 'units'
        units.mkdir()
        options = types.SimpleNamespace(comm_port=None, pg_dsn=None, no_es=False)
        usage = shutil.disk_usage('/')._replace(total=100 * 1024**3, free=80 * 1024**3)
        fake = [mock.patch.object(self.fetch.platform, 'system', return_value='Linux'),
                mock.patch.object(self.fetch.platform, 'machine', return_value='x86_64'),
                mock.patch.object(self.fetch.os, 'sysconf', side_effect=lambda n: 4096 if n == 'SC_PAGE_SIZE' else 2 * 1024**2),
                mock.patch.object(self.fetch.shutil, 'disk_usage', return_value=usage),
                mock.patch.object(self.fetch.Path, 'is_dir', return_value=True)]
        for patch in fake:
            patch.start()
            self.addCleanup(patch.stop)
        check = lambda record=None: self.fetch.preflight(options, record, self.root, units, release)
        check({'state': 'installing'})
        (units / 'cdn-agent.service').write_text('')
        with self.assertRaisesRegex(ValueError, '节点'):
            check({'state': 'installing'})
        (units / 'cdn-agent.service').unlink()
        (self.root / 'bin').mkdir()
        (self.root / 'bin/cdn-master').write_text('')
        with self.assertRaisesRegex(ValueError, '安装记录'):
            check()
        # With an external cluster this machine does not need port 9200.
        (self.root / 'bin/cdn-master').unlink()
        with mock.patch.object(self.fetch.socket, 'socket') as sockets:
            probe = sockets.return_value.__enter__.return_value
            check()
            self.assertIn(mock.call(('0.0.0.0', 9200)), probe.bind.call_args_list)
            probe.reset_mock()
            options.no_es = True
            check()
            self.assertNotIn(mock.call(('0.0.0.0', 9200)), probe.bind.call_args_list)
        release.write_text('ID=centos\nVERSION_ID="7"\n')
        with self.assertRaisesRegex(ValueError, '不支持'):
            check({'state': 'installing'})


if __name__ == '__main__':
    unittest.main()
