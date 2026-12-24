#!/usr/bin/env python3
"""M1-09: fail-closed native license installer (Python standard library only)."""
import argparse
import base64
import datetime
import hashlib
import ipaddress
import json
import os
import platform
import pwd
import re
import secrets
import shutil
import signal
import socket
import ssl
import struct
import subprocess
import sys
import tarfile
import tempfile
import time
import urllib.parse
import urllib.request
from pathlib import Path

HERE = Path(__file__).resolve().parent
LOCK = json.loads((HERE / 'packages.lock.json').read_text())
NAME = re.compile(r'[A-Za-z0-9][A-Za-z0-9._+\-]{0,127}\Z')
HASH = re.compile(r'[0-9a-f]{64}\Z')
USERS = ('cdn-license', 'cdn-license-db', 'cdn-license-redis')
UNITS = ('cdn-license-postgres', 'cdn-license-redis', 'cdn-license-api', 'cdn-license-task')
MAX_ARCHIVE_BYTES = 2 * 1024**3


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, _request, _fp, _code, _message, _headers, _new_url):
        return None


class InstallationFailure(ValueError):
    def __init__(self, failures):
        super().__init__('installation failed and cleanup needs inspection; persistent data retained')
        self.cleanup_errors = failures


def need(condition, message):
    if not condition:
        raise ValueError(message)


def strict_json(raw):
    def pairs(items):
        result = {}
        for key, value in items:
            need(key not in result, 'duplicate JSON field')
            result[key] = value
        return result
    return json.loads(raw, object_pairs_hook=pairs,
                      parse_constant=lambda _: need(False, 'invalid JSON constant'))


def digest(path):
    h = hashlib.sha256()
    with path.open('rb') as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b''):
            h.update(block)
    return h.hexdigest()


def command(args, *, env=None, data=None, timeout=300):
    # Do not print arguments, input, environment or child output: they may contain secrets.
    try:
        result = subprocess.run([str(a) for a in args], input=data, env=env,
                                stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                timeout=timeout, check=False)
    except (OSError, subprocess.TimeoutExpired) as error:
        raise ValueError('required command unavailable or timed out: ' + Path(args[0]).name) from error
    if result.returncode != 0:
        original = subprocess.CalledProcessError(result.returncode, args, result.stdout, result.stderr)
        raise ValueError('command failed: ' + Path(args[0]).name + ' (exit ' + str(result.returncode) + ')') from original
    return result.stdout


def private_write(path, data):
    with path.open('xb') as stream:
        os.chmod(path, 0o600)
        stream.write(data.encode() if isinstance(data, str) else data)
        stream.flush()
        os.fsync(stream.fileno())


def regular(path, limit):
    need(path.is_file() and not path.is_symlink() and path.stat().st_size <= limit,
         'input must be a bounded regular file')


def copy_bounded(source, target, limit):
    # A pre-copy stat alone cannot bound an input that grows or changes while reading.
    total = 0
    with source.open('rb') as src, target.open('xb') as dst:
        os.chmod(target, 0o600)
        while True:
            block = src.read(min(1024 * 1024, limit - total + 1))
            if not block:
                break
            total += len(block)
            need(total <= limit, 'input exceeds the signed or configured size limit')
            dst.write(block)


def verified_inputs(directory, manifest, public_key, key_hash, version, output):
    """Verify the existing pkg/licenseproto release protocol before executing any artifact."""
    regular(manifest, 65536)
    regular(public_key, 4096)
    copy_bounded(manifest, output / 'release-manifest.json', 65536)
    copy_bounded(public_key, output / 'release-public.pem', 4096)
    need(HASH.fullmatch(key_hash) and digest(output / 'release-public.pem') == key_hash,
         'trusted public key SHA-256 mismatch')
    der = command(['openssl', 'pkey', '-pubin', '-in', output / 'release-public.pem', '-pubout', '-outform', 'DER'])
    need(len(der) == 44 and der[:12] == bytes.fromhex('302a300506032b6570032100'),
         'release trust anchor must be Ed25519')
    signed = strict_json((output / 'release-manifest.json').read_bytes())
    need(set(signed) == {'manifest', 'signature'}, 'invalid signed manifest')
    m = signed['manifest']
    need(set(m) == {'schema', 'version', 'channel', 'published_at', 'minimum_upgrade_version', 'files'},
         'invalid release manifest fields')
    need(m['schema'] == 'v1' and m['version'] == version and NAME.fullmatch(version) and
         m['channel'] in ('stable', 'trial') and NAME.fullmatch(m['minimum_upgrade_version']),
         'release version, schema or channel mismatch')
    need(re.fullmatch(r'\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ', m['published_at']),
         'invalid publication time')
    datetime.datetime.strptime(m['published_at'], '%Y-%m-%dT%H:%M:%SZ')
    need(isinstance(m['files'], list) and 1 <= len(m['files']) <= 32, 'invalid release files')
    names = set()
    for f in m['files']:
        need(set(f) == {'name', 'sha256', 'size'} and NAME.fullmatch(f['name']) and
             HASH.fullmatch(f['sha256']) and type(f['size']) is int and
             0 < f['size'] <= MAX_ARCHIVE_BYTES and f['name'] not in names, 'invalid release file')
        names.add(f['name'])
    raw = json.dumps(m, sort_keys=True, separators=(',', ':'), ensure_ascii=True).encode()
    signature = signed['signature']
    need(isinstance(signature, str) and re.fullmatch(r'[A-Za-z0-9_-]{86}', signature),
         'invalid release signature encoding')
    sig = base64.urlsafe_b64decode(signature + '==')
    need(base64.urlsafe_b64encode(sig).decode().rstrip('=') == signature, 'noncanonical signature')
    private_write(output / 'message', b'cdn-go-release-manifest-v1\n' + raw)
    private_write(output / 'signature', sig)
    command(['openssl', 'pkeyutl', '-verify', '-pubin', '-inkey', output / 'release-public.pem', '-rawin',
             '-in', output / 'message', '-sigfile', output / 'signature'])
    for f in m['files']:
        source = directory / f['name']
        regular(source, MAX_ARCHIVE_BYTES)
        # Copy once into a private staging directory; never re-open untrusted inputs after verification.
        target = output / f['name']
        copy_bounded(source, target, f['size'])
        need(target.stat().st_size == f['size'] and digest(target) == f['sha256'],
             'release file SHA-256 or size mismatch')
    return m


def extract_dependencies(archive, target, system):
    target.mkdir(mode=0o700)
    total = 0
    with tarfile.open(archive, 'r:gz') as bundle:
        for index, member in enumerate(bundle):
            need(index < 257, 'too many dependency archive entries')
            need(member.isfile() and NAME.fullmatch(member.name) and
                 member.size > 0 and not (target / member.name).exists(),
                 'dependency archive contains unsafe or duplicate entries')
            total += member.size
            need(total <= MAX_ARCHIVE_BYTES, 'dependency archive too large')
            with bundle.extractfile(member) as src, (target / member.name).open('xb') as dst:
                shutil.copyfileobj(src, dst)
    regular(target / 'packages.json', 65536)
    meta = strict_json((target / 'packages.json').read_bytes())
    need(set(meta) == {'schema', 'system', 'architecture', 'postgres', 'redis', 'packages'} and
         meta['schema'] == 1 and meta['system'] == system and meta['architecture'] == 'amd64' and
         meta['postgres'] == LOCK['postgres'] and meta['redis'] == LOCK['redis'],
         'dependency platform or locked server version mismatch')
    suffix = '.' + LOCK['systems'][system]['family']
    need(isinstance(meta['packages'], list) and 1 <= len(meta['packages']) <= 256,
         'invalid native package inventory')
    names, files = set(), {'packages.json'}
    for item in meta['packages']:
        need(set(item) == {'name', 'version', 'file', 'sha256'} and
             re.fullmatch(r'[a-z0-9][a-z0-9+._-]*', item['name']) and
             re.fullmatch(r'[A-Za-z0-9.+:~_\-]+', item['version']) and
             NAME.fullmatch(item['file']) and item['file'].endswith(suffix) and
             HASH.fullmatch(item['sha256']) and item['file'] not in files and item['name'] not in names,
             'invalid native package identity')
        need(digest(target / item['file']) == item['sha256'], 'native package SHA-256 mismatch')
        names.add(item['name'])
        files.add(item['file'])
    core = ({'postgresql-17', 'postgresql-client-17', 'redis-server', 'redis-tools'}
            if suffix == '.deb' else {'postgresql17-server', 'postgresql17', 'postgresql17-libs', 'redis'})
    need(core <= names and files == {p.name for p in target.iterdir()}, 'native dependency inventory incomplete')
    for item in meta['packages']:
        if item['name'] in core:
            expected = LOCK['postgres'] if item['name'].startswith('postgresql') else LOCK['redis']
            need(re.fullmatch(r'(?:\d+:)?' + re.escape(expected) + r'[-+].+', item['version']),
                 'native server package version differs from lock')
    return meta


def check_binary(path):
    with path.open('rb') as stream:
        header = stream.read(64)
        need(len(header) == 64 and header[:6] == b'\x7fELF\x02\x01' and
             struct.unpack_from('<H', header, 18)[0] == 62, 'binary must be Linux amd64 ELF')
        offset = struct.unpack_from('<Q', header, 32)[0]
        width, count = struct.unpack_from('<HH', header, 54)
        need(width == 56 and 1 <= count <= 128, 'invalid ELF program headers')
        stream.seek(offset)
        for _ in range(count):
            segment = stream.read(width)
            need(len(segment) == width and struct.unpack_from('<I', segment)[0] != 3,
                 'binary must be static (no ELF interpreter)')


def parse_system(path=Path('/etc/os-release')):
    entries = {}
    for line in path.read_text().splitlines():
        if '=' in line:
            key, value = line.split('=', 1)
            entries[key] = value.strip('"\'')
    key = entries.get('ID', '') + ':' + entries.get('VERSION_ID', '')
    if entries.get('ID') in ('rocky', 'almalinux'):
        key = entries['ID'] + ':' + entries.get('VERSION_ID', '').split('.')[0]
    need(key in LOCK['systems'], 'unsupported Linux system')
    return key


def safe_root(value):
    path = Path(value)
    need(path.is_absolute() and re.fullmatch(r'/[A-Za-z0-9_./-]+', str(path)) and
         '..' not in path.parts and str(path) not in ('/', '/opt', '/usr', '/var', '/tmp'),
         'unsafe installation root')
    for p in (path, *path.parents):
        need(not p.is_symlink(), 'installation root must not contain symlinks')
    return path


def refuse_existing(root, unit_dirs=None, default_root=Path('/opt/cdn-go')):
    for directory in (root, default_root):
        need(not (directory / 'bin/cdn-master').exists(), 'master installation detected; mixed installation refused')
    for directory in unit_dirs or map(Path, ('/etc/systemd/system', '/usr/lib/systemd/system', '/lib/systemd/system')):
        need(not list(directory.glob('cdn-master*')) and not list(directory.glob('cdn-license*')),
             'existing service installation detected')
    need(not root.exists(), 'existing or interrupted installation detected; overwrite refused')


def render(template, values):
    for key, value in values.items():
        template = template.replace('@' + key + '@', value)
    need(not re.search(r'@[A-Z_]+@', template), 'unresolved configuration placeholder')
    return template


def prepare_runtime(root, binary, listen, cert, tls_key, dsn, redis_address, redis_password, queue_uri):
    """Pure file staging, also exercised by real PostgreSQL/Redis process integration tests."""
    for name in ('bin', 'conf', 'data', 'logs', 'releases'):
        (root / name).mkdir(mode=0o755, exist_ok=True)
        os.chmod(root / name, 0o755)
    for name in ('conf/license', 'conf/license-keys', 'data/license-releases'):
        (root / name).mkdir(mode=0o700)
    shutil.copyfile(binary, root / 'bin/cdn-license')
    os.chmod(root / 'bin/cdn-license', 0o755)
    for src, name in ((cert, 'license-cert.pem'), (tls_key, 'license-tls.pem')):
        private_write(root / 'conf/license-keys' / name, src.read_bytes())
    key_dir = root / 'conf/license-keys'
    private_write(key_dir / 'license-data.json', json.dumps({
        'active': 'initial-v1', 'keys': {'initial-v1': base64.b64encode(secrets.token_bytes(32)).decode()}}))
    for name in ('license-signing', 'license-release'):
        command(['openssl', 'genpkey', '-algorithm', 'Ed25519', '-out', key_dir / (name + '.pem')])
        os.chmod(key_dir / (name + '.pem'), 0o600)
    values = {'LISTEN': json.dumps(listen), 'CERT': json.dumps(str(key_dir / 'license-cert.pem')),
              'KEY': json.dumps(str(key_dir / 'license-tls.pem'))}
    private_write(root / 'conf/license/license.yaml', render((HERE / 'configs/license.yaml.in').read_text(), values))
    environment = {
        'CDN_LICENSE_DATABASE_DSN': dsn,
        'CDN_LICENSE_REDIS_ADDR': redis_address,
        'CDN_LICENSE_REDIS_PASSWORD': redis_password,
        'CDN_LICENSE_TASK_REDIS_URI': queue_uri,
        'CDN_LICENSE_KEYS_FILE': str(key_dir / 'license-data.json'),
        'CDN_LICENSE_SIGNING_KEY_FILE': str(key_dir / 'license-signing.pem'),
        'CDN_LICENSE_RELEASE_KEY_FILE': str(key_dir / 'license-release.pem'),
        'CDN_LICENSE_RELEASE_DIR': str(root / 'data/license-releases'),
        'CDN_LICENSE_INITIAL_ADMIN_FILE': str(root / 'conf/license-keys/initial-license-admin.txt'),
        'CDN_LICENSE_MIGRATION_LOCK_TIMEOUT': '30s',
    }
    private_write(root / 'conf/license.env', ''.join(k + '=' + json.dumps(v) + '\n' for k, v in environment.items()))
    return environment


class Host:
    """Only this boundary mutates the local Linux host; fixture tests replace it."""
    def preflight(self, root, listen):
        need(os.geteuid() == 0 and platform.system() == 'Linux' and platform.machine() == 'x86_64',
             'installer requires root on Linux x86_64')
        need(Path('/run/systemd/system').is_dir(), 'systemd is required')
        for parent in root.parents:
            if parent.exists():
                info = parent.stat()
                need(info.st_uid == 0 and info.st_mode & 0o022 == 0,
                     'installation parent must be root-owned and not writable by other accounts')
        refuse_existing(root)
        for user in USERS:
            try:
                pwd.getpwnam(user)
            except KeyError:
                continue
            raise ValueError('existing installation account detected')
        for name in ('postgres', 'redis-server'):
            need(shutil.which(name) is None, 'existing database installation detected; dedicated host required')
        need(not list(Path('/usr/lib/postgresql').glob('*/bin/postgres')) and
             not list(Path('/usr').glob('pgsql-*/bin/postgres')), 'existing PostgreSQL detected')
        need(not Path('/etc/postgresql-common/createcluster.conf').exists(), 'existing PostgreSQL configuration detected')
        address, port = listen.rsplit(':', 1)
        for host, p in ((address, int(port)), ('127.0.0.1', 5432), ('127.0.0.1', 6379)):
            with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
                sock.bind((host, p))
        for name in ('openssl', 'systemctl', 'runuser', 'useradd'):
            need(shutil.which(name), 'missing installer prerequisite: ' + name)

    def packages(self, system, directory, meta):
        family = LOCK['systems'][system]['family']
        paths = [directory / item['file'] for item in meta['packages']]
        for item, path in zip(meta['packages'], paths):
            if family == 'deb':
                lines = command(['dpkg-deb', '-f', path, 'Package', 'Version', 'Architecture']).decode().splitlines()
                actual = dict(line.split(': ', 1) for line in lines)
                need(len(lines) == 3 and set(actual) == {'Package', 'Version', 'Architecture'} and
                     actual['Package'] == item['name'] and actual['Version'] == item['version'] and
                     actual['Architecture'] in ('amd64', 'all'),
                     'native Debian package identity mismatch')
            else:
                actual = command(['rpm', '-qp', '--queryformat', '%{NAME}\n%{EVR}\n%{ARCH}', path]).decode().splitlines()
                need(actual[:2] == [item['name'], item['version']] and actual[2] in ('x86_64', 'noarch'),
                     'native RPM package identity mismatch')
        # Vendor post-install scripts must never start an unauthenticated/default cluster.
        command(['systemctl', 'mask', 'postgresql.service', 'postgresql@.service', 'postgresql-17.service',
                 'redis-server.service', 'redis.service'])
        if family == 'deb':
            self.prevent_default_cluster()
            command(['apt-get', '-y', '--no-download', '--no-install-recommends',
                     '-o', 'Dpkg::Options::=--force-confold', 'install', *paths],
                    env={**os.environ, 'DEBIAN_FRONTEND': 'noninteractive'})
        else:
            command(['dnf', '-y', '--disablerepo=*', '--setopt=install_weak_deps=False', 'install', *paths])
        pg = Path(LOCK['systems'][system]['postgres_bin'])
        need(re.fullmatch(r'postgres \(PostgreSQL\) ' + re.escape(LOCK['postgres']) + r'(?: \([^\r\n]+\))?',
                          command([pg / 'postgres', '--version']).decode().strip()),
             'installed PostgreSQL version mismatch')
        need(re.search(r'\bv=' + re.escape(LOCK['redis']) + r'(?:\s|$)',
                       command(['/usr/bin/redis-server', '--version']).decode()), 'installed Redis version mismatch')

    def prevent_default_cluster(self):
        directory = Path('/etc/postgresql-common')
        directory.mkdir(mode=0o755, exist_ok=True)
        path = directory / 'createcluster.conf'
        private_write(path, 'create_main_cluster = false\n')
        os.chmod(path, 0o644)

    def users(self):
        for user in USERS:
            command(['useradd', '--system', '--user-group', '--no-create-home', '--shell', '/usr/sbin/nologin', user])

    def own(self, path, user, recursive=False):
        account = pwd.getpwnam(user)
        paths = [path, *path.rglob('*')] if recursive else [path]
        for child in paths:
            os.chown(child, account.pw_uid, account.pw_gid)

    def units(self, root, pg):
        for name in UNITS:
            content = render((HERE / (name + '.service')).read_text(), {'ROOT': str(root), 'POSTGRES_BIN': str(pg)})
            path = Path('/etc/systemd/system') / (name + '.service')
            private_write(path, content)
            os.chmod(path, 0o644)
        command(['systemctl', 'daemon-reload'])

    def start(self, name):
        command(['systemctl', 'start', name + '.service'])

    def stop(self, name):
        command(['systemctl', 'stop', name + '.service'])

    def enable(self):
        command(['systemctl', 'enable', *[name + '.service' for name in UNITS]])

    def disable(self):
        command(['systemctl', 'disable', *[name + '.service' for name in UNITS]])

    def initialize_database(self, root, pg, password):
        directory = root / 'data/license-postgres'
        directory.mkdir(mode=0o700)
        self.own(directory, 'cdn-license-db')
        admin_file = root / 'conf/license-postgres-password'
        private_write(admin_file, secrets.token_hex(32))
        self.own(admin_file, 'cdn-license-db')
        command(['runuser', '-u', 'cdn-license-db', '--', pg / 'initdb', '-D', directory,
                 '--username=cdn-license-db', '--auth-local=peer', '--auth-host=scram-sha-256',
                 '--encoding=UTF8', '--locale=C', '--pwfile=' + str(admin_file)])
        admin_file.unlink()
        with (directory / 'postgresql.conf').open('a') as cfg:
            cfg.write("\nlisten_addresses = '127.0.0.1'\nport = 5432\nunix_socket_directories = '" + str(directory) + "'\n")
        self.start('cdn-license-postgres')
        last_error = None
        for _ in range(60):
            try:
                command([pg / 'pg_isready', '-h', directory, '-U', 'cdn-license-db'], timeout=2)
                break
            except ValueError as error:
                last_error = error
                time.sleep(0.5)
        else:
            raise ValueError('PostgreSQL readiness timed out') from last_error
        # This SQL creates infrastructure only. All identities/business defaults are seeded in Go.
        sql = ("SET log_statement = 'none';\nSET log_min_error_statement = 'panic';\n"
               "CREATE ROLE cdn_license LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD '" + password + "';\n"
               "CREATE DATABASE cdn_license OWNER cdn_license;\n")
        command(['runuser', '-u', 'cdn-license-db', '--', pg / 'psql', '-h', directory,
                 '-U', 'cdn-license-db', '-d', 'postgres', '-v', 'ON_ERROR_STOP=1'], data=sql.encode())

    def bootstrap(self, root, environment):
        for mode in ('migrate', 'initialize'):
            command(['runuser', '-u', 'cdn-license', '--', root / 'bin/cdn-license', mode,
                     '--conf', root / 'conf/license'], env=environment, timeout=90)

    def health(self, url, ca):
        context = ssl.create_default_context(cafile=str(ca) if ca else None)
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect(),
                                            urllib.request.HTTPSHandler(context=context))
        last_error = None
        for _ in range(60):
            try:
                with opener.open(url + '/healthz', timeout=2) as result:
                    need(result.status == 200 and strict_json(result.read(4096)) == {'status': 'ok'},
                         'unhealthy license API')
                command(['systemctl', 'is-active', '--quiet', *[name + '.service' for name in UNITS]])
                return
            except (OSError, ValueError) as error:
                last_error = error
                time.sleep(0.5)
        raise ValueError('HTTPS service readiness timed out') from last_error


def install(options, host=None):
    host = host or Host()
    root = safe_root(options.root)
    host.preflight(root, options.listen)
    system = parse_system()
    url = urllib.parse.urlsplit(options.url)
    need(url.scheme == 'https' and url.hostname and not url.username and not url.password and
         url.path in ('', '/') and not url.query and not url.fragment, 'portal URL must be an HTTPS origin')
    portal = options.url.rstrip('/')
    address, port = options.listen.rsplit(':', 1)
    need(ipaddress.ip_address(address).version == 4 and 1 <= int(port) <= 65535, 'invalid IPv4 listen address')
    need((url.port or 443) == int(port), 'portal URL and listen port mismatch')
    # All validation and unpacking occur before the first persistent write or package install.
    with tempfile.TemporaryDirectory(prefix='cdn-license-verify-') as temporary:
        staged = Path(temporary)
        regular(options.cert, 1024 * 1024)
        regular(options.tls_key, 16384)
        need(options.tls_key.stat().st_mode & 0o777 == 0o600, 'TLS key must be 0600')
        cert, tls_key = staged / 'tls-cert.pem', staged / 'tls-key.pem'
        copy_bounded(options.cert, cert, 1024 * 1024)
        copy_bounded(options.tls_key, tls_key, 16384)
        ca = None
        if options.ca:
            regular(options.ca, 1024 * 1024)
            ca = staged / 'tls-ca.pem'
            copy_bounded(options.ca, ca, 1024 * 1024)
        ssl.create_default_context(cafile=str(ca) if ca else None)
        command(['openssl', 'x509', '-in', cert, '-checkend', '0', '-noout'])
        check = '-checkip' if re.fullmatch(r'[0-9.]+', url.hostname) else '-checkhost'
        # OpenSSL reports a mismatch on stdout; some releases also exit non-zero (3.5 does).
        try:
            matched = command(['openssl', 'x509', '-in', cert, check, url.hostname, '-noout'])
        except ValueError as error:
            matched = getattr(error.__cause__, 'stdout', None) or b''
        need(b' does match certificate' in matched and b'NOT match' not in matched,
             'TLS certificate does not match the license URL host')
        pub = command(['openssl', 'x509', '-in', cert, '-pubkey', '-noout'])
        need(pub == command(['openssl', 'pkey', '-in', tls_key, '-pubout']), 'TLS key/certificate mismatch')
        manifest = verified_inputs(options.files, options.manifest, options.public_key,
                                   options.public_key_sha256, options.version, staged)
        bundle = 'license-dependencies-' + system.replace(':', '-') + '-amd64.tar.gz'
        need({f['name'] for f in manifest['files']} == {'cdn-license', bundle}, 'unexpected license artifact set')
        check_binary(staged / 'cdn-license')
        meta = extract_dependencies(staged / bundle, staged / 'packages', system)
        root.parent.mkdir(parents=True, exist_ok=True)
        root.mkdir(mode=0o755)  # Atomic claim; concurrent/repeated installers cannot overwrite it.
        os.chmod(root, 0o755)
        state = root / 'license-install-state.json'
        private_write(state, json.dumps({'version': options.version, 'state': 'installing'}))
        started = []
        enabling = False
        try:
            host.packages(system, staged / 'packages', meta)
            host.users()
            db_password, redis_password = secrets.token_hex(32), secrets.token_hex(32)
            environment = prepare_runtime(root, staged / 'cdn-license', options.listen, cert, tls_key,
                                          'postgres://cdn_license:' + db_password + '@127.0.0.1:5432/cdn_license?sslmode=disable',
                                          '127.0.0.1:6379', redis_password,
                                          'redis://:' + redis_password + '@127.0.0.1:6379/2')
            # The key directory is traversable only by the license service account.
            host.own(root / 'conf/license', 'cdn-license', True)
            host.own(root / 'conf/license-keys', 'cdn-license', True)
            host.own(root / 'data/license-releases', 'cdn-license', True)
            redis_dir = root / 'data/license-redis'
            redis_dir.mkdir(mode=0o700)
            host.own(redis_dir, 'cdn-license-redis')
            redis_config = root / 'conf/license-redis.conf'
            private_write(redis_config, 'bind 127.0.0.1\nport 6379\nprotected-mode yes\ndaemonize no\n'
                          'appendonly yes\nappendfsync everysec\ndir ' + str(redis_dir) + '\n'
                          'requirepass ' + redis_password + '\n')
            host.own(redis_config, 'cdn-license-redis')
            pg = Path(LOCK['systems'][system]['postgres_bin'])
            host.units(root, pg)
            started.append('cdn-license-postgres')
            host.initialize_database(root, pg, db_password)
            started.append('cdn-license-redis')
            host.start('cdn-license-redis')
            # Environment is passed directly, never interpolated into shell or command arguments.
            clean_env = {'PATH': '/usr/sbin:/usr/bin:/sbin:/bin', **environment}
            host.bootstrap(root, clean_env)
            for name in ('cdn-license-api', 'cdn-license-task'):
                started.append(name)
                host.start(name)
            host.health(portal, ca)
            enabling = True
            host.enable()
            shutil.copyfile(staged / 'release-manifest.json', root / 'releases/license-manifest.json')
            shutil.copyfile(staged / 'release-public.pem', root / 'releases/license-release-public.pem')
            state.write_text(json.dumps({'version': options.version, 'state': 'installed', 'system': system}))
        except BaseException as original:
            # Never drop databases, remove keys or recursively delete persistent paths on failure.
            cleanup_errors = []
            if enabling:
                try:
                    host.disable()
                except ValueError as error:
                    cleanup_errors.append(error)
                    print('Service disable failed; inspect license units', file=sys.stderr)
            for name in reversed(started):
                try:
                    host.stop(name)
                except ValueError as error:
                    cleanup_errors.append(error)
                    print('Service stop failed; inspect ' + name + '.service', file=sys.stderr)
            try:
                state.write_text(json.dumps({'version': options.version, 'state': 'failed'}))
            except OSError as error:
                cleanup_errors.append(error)
            if cleanup_errors:
                raise InstallationFailure(cleanup_errors) from original
            raise
    print('License portal: ' + portal + '/seller/login')
    print('Initial administrator credential file: ' + str(root / 'conf/license-keys/initial-license-admin.txt'))
    print('First login requires a new password and TOTP. No credentials are printed.')


def main():
    need(sys.version_info >= (3, 9), 'installer requires Python 3.9+')
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--version', required=True)
    parser.add_argument('--files', type=Path, required=True)
    parser.add_argument('--manifest', type=Path, required=True)
    parser.add_argument('--public-key', type=Path, required=True)
    parser.add_argument('--public-key-sha256', required=True)
    parser.add_argument('--url', required=True)
    parser.add_argument('--cert', type=Path, required=True)
    parser.add_argument('--tls-key', type=Path, required=True)
    parser.add_argument('--ca', type=Path)
    parser.add_argument('--root', default='/opt/cdn-go')
    parser.add_argument('--listen', default='0.0.0.0:443')
    def interrupted(_number, _frame):
        raise InterruptedError('installation interrupted; persistent data retained')
    for sig in (signal.SIGTERM, signal.SIGINT):
        signal.signal(sig, interrupted)
    install(parser.parse_args())


if __name__ == '__main__':
    try:
        main()
    except (ValueError, OSError, KeyError, TypeError, tarfile.TarError) as error:
        # OS errors may embed input names; do not print user-supplied paths or raw exceptions.
        reason = str(error) if isinstance(error, ValueError) else type(error).__name__
        sys.exit('License installation failed: ' + reason)
