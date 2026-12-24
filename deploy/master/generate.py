#!/usr/bin/env python3
"""M9-01: keys, certificates, configuration and environment of one master (§15.2).

Everything here only writes below the given root, so it runs unchanged in tests.
Secrets are created once: a repeated or resumed install keeps what exists.
"""
import base64
import hashlib
import json
import os
import re
import secrets
import subprocess
import tempfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
UNITS = ('cdn-master-api', 'cdn-master-task')
# §11.1: the 9200 whitelist, unless the operator manages the firewall. Installed name to
# packaged file: the installer refuses '@' in package entry names.
FIREWALL_UNITS = {'cdn-master-es-firewall.socket': 'cdn-master-es-firewall.socket',
                  'cdn-master-es-firewall@.service': 'cdn-master-es-firewall-request.service',
                  'cdn-master-es-firewall-restore.service': 'cdn-master-es-firewall-restore.service'}
ACME_DIRECTORY = 'https://acme-v02.api.letsencrypt.org/directory'
# Internal certificates have no automatic renewal; the portal one is replaced by ACME.
CERT_DAYS = '3650'
CONFIGS = ('server', 'data', 'auth', 'portal', 'storage', 'license', 'logger', 'diagnostics')


def openssl(*args):
    # Output is discarded on purpose: several commands print key material.
    result = subprocess.run(['openssl', *map(str, args)], stdout=subprocess.PIPE,
                            stderr=subprocess.PIPE, timeout=120, check=False)
    if result.returncode != 0:
        raise ValueError('openssl ' + str(args[0]) + ' failed')
    return result.stdout


def write(path, data, mode):
    """Atomically replace a file with the given mode; content never appears in a world readable file."""
    data = data.encode() if isinstance(data, str) else data
    handle, temporary = tempfile.mkstemp(dir=path.parent, prefix='.cdn-')
    try:
        os.fchmod(handle, mode)
        with os.fdopen(handle, 'wb') as stream:
            stream.write(data)
            stream.flush()
            os.fsync(stream.fileno())
        os.replace(temporary, path)
    finally:
        if os.path.exists(temporary):
            os.unlink(temporary)


def keep(path, make, mode=0o600):
    """Create a secret only when it is missing."""
    if not path.exists():
        write(path, make(), mode)
    return path.read_bytes()


def directories(root):
    for name, mode in (('', 0o755), ('bin', 0o755), ('releases', 0o755), ('conf', 0o755),
                       ('conf/app', 0o750), ('conf/keys', 0o700), ('conf/portal', 0o700),
                       ('conf/es', 0o700), ('conf/bootstrap', 0o755), ('firewall', 0o755), ('data', 0o750), ('data/files', 0o750),
                       ('data/audit-archive', 0o750), ('logs', 0o750)):
        path = root / name
        path.mkdir(mode=mode, exist_ok=True)
        os.chmod(path, mode)


def passwords(root):
    """Database, Redis and Elasticsearch passwords, kept for root only."""
    names = ('database', 'redis', 'es_master', 'es_admin')
    raw = keep(root / 'conf/secrets.json',
               lambda: json.dumps({name: secrets.token_urlsafe(32) for name in names}))
    values = json.loads(raw)
    if set(values) != set(names) or not all(re.fullmatch(r'[A-Za-z0-9_-]{43}', v) for v in values.values()):
        raise ValueError('conf/secrets.json is damaged')
    return values


def extensions(names):
    """One openssl config so the certificate carries exactly these extensions."""
    return '''[req]
distinguished_name = dn
prompt = no
[dn]
CN = cdn-go
[ca]
basicConstraints = critical,CA:TRUE
keyUsage = critical,keyCertSign,cRLSign
subjectKeyIdentifier = hash
[leaf]
basicConstraints = critical,CA:FALSE
keyUsage = critical,digitalSignature
extendedKeyUsage = serverAuth
subjectKeyIdentifier = hash
subjectAltName = ''' + names + '\n'


EC = ('-newkey', 'ec', '-pkeyopt', 'ec_paramgen_curve:P-256', '-nodes')


def authority(cert, key, name, work):
    if cert.exists() and key.exists():
        return
    config = work / 'ca.cnf'
    config.write_text(extensions('IP:127.0.0.1'))
    openssl('req', '-x509', *EC, '-config', config, '-extensions', 'ca', '-subj', '/CN=' + name,
            '-days', CERT_DAYS, '-keyout', work / 'ca.key', '-out', work / 'ca.crt')
    write(key, (work / 'ca.key').read_bytes(), 0o600)
    write(cert, (work / 'ca.crt').read_bytes(), 0o600)


def server_certificate(cert, key, names, work, ca=None, ca_key=None):
    """A server certificate, signed by the given authority or by itself."""
    if cert.exists() and key.exists():
        return
    config = work / 'leaf.cnf'
    config.write_text(extensions(names))
    new_key, out = work / 'leaf.key', work / 'leaf.crt'
    if ca is None:
        openssl('req', '-x509', *EC, '-config', config, '-extensions', 'leaf', '-subj', '/CN=cdn-go master',
                '-days', CERT_DAYS, '-keyout', new_key, '-out', out)
    else:
        request = work / 'leaf.csr'
        openssl('req', '-new', *EC, '-config', config, '-subj', '/CN=cdn-go master', '-keyout', new_key,
                '-out', request)
        openssl('x509', '-req', '-in', request, '-CA', ca, '-CAkey', ca_key, '-set_serial',
                '0x' + secrets.token_hex(16), '-days', CERT_DAYS, '-extfile', config, '-extensions', 'leaf',
                '-out', out)
    write(key, new_key.read_bytes(), 0o600)
    write(cert, out.read_bytes(), 0o600)


def keys(root, settings):
    """Every key and certificate of the master (§15.2 step 4)."""
    store = root / 'conf/keys'
    keep(store / 'master-data.json', lambda: json.dumps(
        {'active': 'initial-v1', 'keys': {'initial-v1': base64.b64encode(secrets.token_bytes(32)).decode()}}))
    keep(store / 'file-url.key', lambda: secrets.token_bytes(32))
    keep(store / 'config-signing.pem', lambda: openssl('genpkey', '-algorithm', 'Ed25519'))
    keep(root / 'conf/jwt.key', lambda: openssl('genpkey', '-algorithm', 'RSA', '-pkeyopt', 'rsa_keygen_bits:2048'))
    ip = settings['master_ip']
    with tempfile.TemporaryDirectory(dir=root / 'conf') as temporary:
        work = Path(temporary)
        # The communication CA key stays with root; the master only reads the certificates.
        authority(store / 'communication-ca.crt', root / 'conf/communication-ca.key',
                  'cdn-go communication CA', work)
        server_certificate(store / 'communication.crt', store / 'communication.key',
                           'IP:' + ip + ',IP:127.0.0.1', work,
                           store / 'communication-ca.crt', root / 'conf/communication-ca.key')
        if settings.get('es_external'):
            # The operator's authority; master and nodes trust only this file.
            write(store / 'es-ca.crt', settings['es_ca_pem'], 0o600)
        else:
            authority(root / 'conf/es/ca.crt', root / 'conf/es/ca.key', 'cdn-go Elasticsearch CA', work)
            server_certificate(root / 'conf/es/es.crt', root / 'conf/es/es.key', 'IP:127.0.0.1,IP:' + ip, work,
                               root / 'conf/es/ca.crt', root / 'conf/es/ca.key')
            keep(store / 'es-ca.crt', (root / 'conf/es/ca.crt').read_bytes)
        server_certificate(root / 'conf/portal/tls.crt', root / 'conf/portal/tls.key',
                           'DNS:' + settings['admin_domain'] + ',DNS:' + settings['user_domain'], work)
    # The application accepts an existing initial password file (R-AUTH-05).
    keep(root / 'conf/initial-admin.txt', lambda: 'Aa1!' + secrets.token_urlsafe(24) + '\n')


def fingerprint(pem):
    body = re.search(r'-----BEGIN [A-Z ]+-----(.*?)-----END', pem, re.S)
    if not body:
        raise ValueError('not a PEM document')
    return hashlib.sha256(base64.b64decode(''.join(body.group(1).split()))).hexdigest()


def bootstrap_files(root, release_public):
    """The two public files a node installation needs, and their fingerprints."""
    target = root / 'conf/bootstrap'
    ca = (root / 'conf/keys/communication-ca.crt').read_text()
    public = release_public.read_text()
    write(target / 'communication-ca.pem', ca, 0o644)
    write(target / 'release-public.pem', public, 0o644)
    return {'communication-ca.pem': fingerprint(ca), 'release-public.pem': fingerprint(public)}


def render(template, values):
    for key, value in values.items():
        template = template.replace('@' + key + '@', value)
    if re.search(r'@[A-Z_]+@', template):
        raise ValueError('unresolved configuration placeholder')
    return template


def block(pem):
    return ''.join('      ' + line + '\n' for line in pem.strip().splitlines())


def configs(root, settings):
    private = (root / 'conf/jwt.key').read_text()
    public = openssl('pkey', '-in', root / 'conf/jwt.key', '-pubout').decode()
    values = {
        'HTTPS_ADDRESS': json.dumps(settings.get('https_address', ':443')),
        'HTTP_ADDRESS': json.dumps(settings.get('http_address', ':80')),
        'COMM_ADDRESS': json.dumps(':' + str(settings['comm_port'])),
        'ADMIN_DOMAIN': json.dumps(settings['admin_domain']),
        'USER_DOMAIN': json.dumps(settings['user_domain']),
        'ROOT': str(root),
        'LICENSE_URL': json.dumps(settings['license_url']),
        'JWT_PRIVATE': block(private),
        'JWT_PUBLIC': block(public),
    }
    for name in CONFIGS:
        content = render((HERE / 'configs' / (name + '.yaml.in')).read_text(), values)
        write(root / 'conf/app' / (name + '.yaml'), content, 0o640)


def environment(root, release, settings, secret):
    """Environment of both services and of the one-shot commands."""
    database = settings.get('pg_dsn') or (
        'postgres://cdn_master:' + secret['database'] + '@127.0.0.1:5432/cdn_master?sslmode=disable')
    store = root / 'conf/keys'
    values = {
        'CDN_MASTER_DATABASE_DSN': database,
        'CDN_MASTER_REDIS_ADDR': '127.0.0.1:6379',
        'CDN_MASTER_REDIS_PASSWORD': secret['redis'],
        'CDN_MASTER_TASK_REDIS_URI': 'redis://:' + secret['redis'] + '@127.0.0.1:6379/1',
        'CDN_MASTER_KEYS_FILE': str(store / 'master-data.json'),
        'CDN_MASTER_FILE_SIGNING_KEY_FILE': str(store / 'file-url.key'),
        'CDN_MASTER_CONFIG_SIGNING_KEY_FILE': str(store / 'config-signing.pem'),
        'CDN_MASTER_INITIAL_ADMIN_FILE': str(root / 'conf/initial-admin.txt'),
        'CDN_MASTER_COMMUNICATION_PUBLIC_URL': 'https://' + settings['master_ip'] + ':' + str(settings['comm_port']),
        'CDN_MASTER_NODE_CATALOG_FILE': str(release / 'node/catalog.json'),
        'CDN_MASTER_MONITOR_ARTIFACT_CATALOG_FILE': str(release / 'monitor/catalog.json'),
        'CDN_MASTER_RELEASE_PUBLIC_KEY_FILE': str(release / 'release-public.pem'),
        'CDN_MASTER_LICENSE_URL': settings['license_url'],
        'CDN_MASTER_ES_URL': 'https://127.0.0.1:9200',
        'CDN_MASTER_ES_NODE_URL': 'https://' + settings['master_ip'] + ':9200',
        'CDN_MASTER_ES_CA_FILE': str(store / 'es-ca.crt'),
        'CDN_MASTER_ES_USERNAME': 'cdn_master',
        'CDN_MASTER_ES_PASSWORD': secret['es_master'],
        'AUDIT_ARCHIVE_DIR': str(root / 'data/audit-archive'),
    }
    if settings.get('es_external'):
        # Nodes reach the external cluster through the same address as the master.
        del values['CDN_MASTER_ES_NODE_URL']
        values.update(CDN_MASTER_ES_URL=settings['es_url'], CDN_MASTER_ES_USERNAME=settings['es_user'],
                      CDN_MASTER_ES_PASSWORD=secret['es_external'])
    if settings.get('es_firewall'):
        values['CDN_MASTER_ES_FIREWALL_MODE'] = 'MANAGED'
        values['CDN_MASTER_ES_FIREWALL_DRIVER'] = str(root / 'firewall/es-firewall')
        values['CDN_MASTER_ES_FIREWALL_MASTER_IPS'] = settings['master_ip']
    if settings.get('acme_directory'):
        values['CDN_MASTER_PORTAL_ACME_DIRECTORY'] = settings['acme_directory']
        if settings.get('acme_email'):
            values['CDN_MASTER_PORTAL_ACME_EMAIL'] = settings['acme_email']
    for name, value in values.items():
        if any(c in value for c in '\r\n\x00'):
            raise ValueError(name + ' contains a control character')
    return values


def environment_file(values):
    # systemd reads double quoted values with backslash escapes.
    return ''.join(k + '="' + v.replace('\\', '\\\\').replace('"', '\\"') + '"\n' for k, v in values.items())


def units(root):
    return {name: render((HERE / (name + '.service')).read_text(), {'ROOT': str(root)}) for name in UNITS}


def firewall_units(root):
    return {name: render((HERE / source).read_text(), {'ROOT': str(root)}) for name, source in FIREWALL_UNITS.items()}


def heap_gigabytes(memory_bytes):
    """§11.1: 40% of physical memory, at most 16 GB."""
    return max(1, min(16, int(memory_bytes * 0.4 / 1024**3)))


def elasticsearch_config(es_dir, master_ip, local):
    # A NAT address is not on any interface, so it cannot be bound; the firewall restricts 9200.
    hosts = '["127.0.0.1", "' + master_ip + '"]' if local else '"0.0.0.0"'
    lines = ['# Written by the cdn-go master installer (M9-01).', 'cluster.name: cdn-go', 'node.name: cdn-master',
             'path.data: ' + json.dumps(str(es_dir)), 'path.logs: /var/log/elasticsearch',
             'discovery.type: single-node', 'http.host: ' + hosts, 'http.port: 9200', 'transport.host: 127.0.0.1',
             'xpack.security.enabled: true', 'xpack.security.autoconfiguration.enabled: false']
    for layer in ('http', 'transport'):
        prefix = 'xpack.security.' + layer + '.ssl.'
        lines += [prefix + 'enabled: true', prefix + 'key: certs/cdn-go/es.key',
                  prefix + 'certificate: certs/cdn-go/es.crt',
                  prefix + 'certificate_authorities: ["certs/cdn-go/ca.crt"]']
    lines.append('xpack.security.transport.ssl.verification_mode: certificate')
    return '\n'.join(lines) + '\n'


# What the master's Elasticsearch account may do (§11.1).
ES_ROLE = {
    'cluster': ['monitor', 'manage_index_templates', 'manage_ilm', 'manage_own_api_key'],
    'indices': [
        {'names': ['cdn-*'], 'privileges': ['manage', 'read', 'write', 'view_index_metadata']},
        {'names': ['.ds-cdn-monitor-result-*'], 'privileges': ['index', 'read', 'view_index_metadata'],
         'allow_restricted_indices': False},
    ],
}
