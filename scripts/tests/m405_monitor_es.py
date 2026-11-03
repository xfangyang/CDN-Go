#!/usr/bin/env python3
"""Own the fresh M4-05 TLS Elasticsearch test instance, never historical stores.

The service uses a dedicated master account. Its test-only credentials stay in
private local metadata and child environments, never command arguments or logs.
This helper does not start Filebeat or change its existing privileges.
"""
import argparse
import base64
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import secrets
import ssl
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

from m402_dns_runtime import private_json


ROOT = Path(__file__).resolve().parents[2]
FINAL = ROOT / 'frontend/admin/vue-vben/.cache/review/M4-05-final'
DIRECTORY = FINAL / 'es'
PRIVATE = DIRECTORY / 'private.json'
LOGS = ROOT / 'dist/validation/M4-05'
TASK = 'M4-05'


def master_role(include_backing=True):
    role = {'cluster': ['monitor', 'manage_index_templates', 'manage_ilm'],
            'indices': [{'names': ['cdn-*'], 'privileges': ['manage', 'read', 'write', 'view_index_metadata']}]}
    if include_backing:
        supplement = json.loads((ROOT / 'deploy/master/es-monitor-projection-role.json').read_text())
        expected = {'cluster': [], 'indices': [{'names': ['.ds-cdn-monitor-result-*'],
                    'privileges': ['index', 'read', 'view_index_metadata'], 'allow_restricted_indices': False}]}
        if supplement != expected:
            raise RuntimeError('M405_ES_MONITOR_ROLE_CONTRACT_CHANGED')
        role['indices'].extend(supplement['indices'])
    return role


def canonical_role(role):
    if any(role.get(key) for key in ('applications', 'global', 'run_as', 'remote_indices', 'remote_cluster', 'restriction')):
        raise RuntimeError('M405_ES_ROLE_NOT_OWNED')
    indices = []
    for row in role['indices']:
        if row.get('field_security') or row.get('query') or row.get('allow_restricted_indices', False):
            raise RuntimeError('M405_ES_ROLE_NOT_OWNED')
        indices.append({'names': sorted(row['names']), 'privileges': sorted(row['privileges'])})
    return {'cluster': sorted(role['cluster']), 'indices': sorted(indices, key=lambda row: row['names'])}


def command(args, *, environment=None, timeout=120, input_text=None):
    result = subprocess.run(args, env=environment, capture_output=True,
                            text=True, timeout=timeout, check=False, input=input_text)
    if result.returncode:
        # A Docker error may quote environment values; do not relay its text.
        raise RuntimeError('M405_ES_COMMAND_FAILED:' + Path(args[0]).name)
    return result.stdout.strip()


def owner():
    value = json.loads((FINAL / 'ownership.json').read_text())
    if value.get('task') != TASK or not re.fullmatch(r'[a-f0-9]{24}', value.get('runId', '')):
        raise RuntimeError('M405_ES_OWNER_INVALID')
    if not (FINAL / 'PENDING').is_file() and not (FINAL / 'UI_SUCCESS').is_file():
        raise RuntimeError('M405_ES_GROUP_MARKER_REQUIRED')
    return value


def verify(kind, name, run_id):
    label = '{{index .Labels "cdn-go.e2e.run"}}|{{index .Labels "cdn-go.e2e.task"}}' if kind == 'volume' else '{{index .Config.Labels "cdn-go.e2e.run"}}|{{index .Config.Labels "cdn-go.e2e.task"}}'
    args = ['docker', 'volume', 'inspect'] if kind == 'volume' else ['docker', 'inspect']
    if command([*args, '--format', label, name]) != run_id + '|' + TASK:
        raise RuntimeError('M405_ES_RESOURCE_OWNER_CHANGED')


def state():
    value = json.loads(PRIVATE.read_text())
    run_id = owner()['runId']
    expected = 'cdn-go-e2e-' + run_id + '-es'
    if value.get('runId') != run_id or value.get('container') != expected:
        raise RuntimeError('M405_ES_RECEIPT_INVALID')
    if value.get('phase') != 'READY':
        raise RuntimeError('M405_ES_PREPARATION_INCOMPLETE')
    verify('container', expected, run_id)
    for name in value['volumes']:
        if name not in (expected + '-certs', expected + '-data'):
            raise RuntimeError('M405_ES_VOLUME_SCOPE_INVALID')
        verify('volume', name, run_id)
    return value


def request(value, method, path, body=None, *, admin=False):
    context = ssl.create_default_context(cafile=value['caFile'])
    password = value['adminPassword'] if admin else value['password']
    username = 'elastic' if admin else value['username']
    authorization = base64.b64encode((username + ':' + password).encode()).decode()
    raw = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(value['url'] + path, data=raw, method=method,
                                 headers={'Authorization': 'Basic ' + authorization,
                                          'Content-Type': 'application/json'})
    try:
        with urllib.request.urlopen(req, context=context, timeout=10) as response:
            return json.load(response)
    except urllib.error.HTTPError as error:
        raise RuntimeError('M405_ES_HTTP_' + str(error.code)) from None


def wait_ready(value):
    deadline = time.monotonic() + 180
    while True:
        try:
            result = request(value, 'GET', '/', admin=True)
            if result['version']['number'] != '9.5.4':
                raise RuntimeError('M405_ES_VERSION_MISMATCH')
            return
        except RuntimeError as error:
            if str(error) != 'M405_ES_HTTP_503':
                raise
            if time.monotonic() >= deadline:
                raise RuntimeError('M405_ES_START_TIMEOUT') from None
            time.sleep(.5)
        except (urllib.error.URLError, TimeoutError, ConnectionError):
            if time.monotonic() >= deadline:
                raise RuntimeError('M405_ES_START_TIMEOUT') from None
            time.sleep(.5)


def prepare_certificates(certs):
    (certs / 'ca.cnf').write_text('[req]\nprompt=no\ndistinguished_name=dn\nx509_extensions=ca_extensions\n[dn]\nCN=TEST ONLY M405 Elasticsearch CA\n[ca_extensions]\nbasicConstraints=critical,CA:TRUE\nkeyUsage=critical,keyCertSign,cRLSign\nsubjectKeyIdentifier=hash\nauthorityKeyIdentifier=keyid:always\n')
    command(['openssl', 'req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-sha256',
             '-days', '365', '-config', str(certs / 'ca.cnf'),
             '-keyout', str(certs / 'ca.key'), '-out', str(certs / 'ca.crt')])
    command(['openssl', 'req', '-newkey', 'rsa:2048', '-nodes', '-sha256',
             '-subj', '/CN=es', '-keyout', str(certs / 'es.key'),
             '-out', str(certs / 'es.csr')])
    (certs / 'extensions.cnf').write_text('subjectAltName=DNS:es,DNS:localhost,IP:127.0.0.1,IP:::1\nbasicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth,clientAuth\nsubjectKeyIdentifier=hash\nauthorityKeyIdentifier=keyid,issuer\n')
    command(['openssl', 'x509', '-req', '-in', str(certs / 'es.csr'),
             '-CA', str(certs / 'ca.crt'), '-CAkey', str(certs / 'ca.key'),
             '-CAcreateserial', '-days', '7', '-sha256',
             '-extfile', str(certs / 'extensions.cnf'), '-out', str(certs / 'es.crt')])
    for path in certs.iterdir():
        path.chmod(0o600)


def prepare():
    run_id = owner()['runId']
    if (FINAL / 'UI_SUCCESS').exists() or not (FINAL / 'PENDING').is_file():
        raise RuntimeError('M405_ES_PREPARE_REQUIRES_PENDING_GROUP')
    if DIRECTORY.exists():
        raise RuntimeError('M405_ES_ALREADY_EXISTS_USE_START')
    DIRECTORY.mkdir(mode=0o700)
    certs = DIRECTORY / 'certs'
    certs.mkdir(mode=0o700)
    LOGS.mkdir(parents=True, exist_ok=True)
    lock = json.loads((ROOT / 'deploy/dev/es-probe/images.lock.json').read_text())
    machine = platform.machine().lower()
    arch = {'arm64': 'arm64', 'aarch64': 'arm64', 'x86_64': 'amd64', 'amd64': 'amd64'}.get(machine)
    if arch is None:
        raise RuntimeError('M405_ES_HOST_ARCH_UNSUPPORTED')
    image = lock['elasticsearch']['repository'] + '@' + lock['elasticsearch'][arch]
    details = json.loads(command(['docker', 'image', 'inspect', image]))[0]
    if details['Architecture'] != arch or image not in details['RepoDigests']:
        raise RuntimeError('M405_ES_IMAGE_PLATFORM_OR_DIGEST_MISMATCH')
    name = 'cdn-go-e2e-' + run_id + '-es'
    value = {'task': TASK, 'runId': run_id, 'container': name,
             'helper': name + '-cert-init', 'image': image, 'arch': arch, 'phase': 'PREPARING',
             'volumes': [], 'caFile': str(certs / 'ca.crt'),
             'username': 'm405_master', 'password': 'FAKE_M405_' + secrets.token_urlsafe(32),
             'adminPassword': 'FAKE_M405_ADMIN_' + secrets.token_urlsafe(32)}
    private_json(PRIVATE, value)
    prepare_certificates(certs)
    for suffix in ('certs', 'data'):
        volume = name + '-' + suffix
        command(['docker', 'volume', 'create', '--label', 'cdn-go.e2e.run=' + run_id,
                 '--label', 'cdn-go.e2e.task=' + TASK, volume])
        value['volumes'].append(volume)
        private_json(PRIVATE, value)
    labels = ['--label', 'cdn-go.e2e.run=' + run_id, '--label', 'cdn-go.e2e.task=' + TASK]
    command(['docker', 'run', '--name', value['helper'], *labels, '--user', '0:0',
             '--platform', 'linux/' + arch, '--mount', 'type=bind,source=' + str(certs) + ',target=/source,readonly',
             '--mount', 'type=volume,source=' + name + '-certs,target=/certs', image,
             'bash', '-euc', 'mkdir -p /certs/es /certs/ca\ncp /source/es.key /certs/es/es.key\ncp /source/es.crt /certs/es/es.crt\ncp /source/ca.crt /certs/ca/ca.crt\nchown -R 1000:0 /certs\nchmod 0700 /certs /certs/es /certs/ca\nchmod 0600 /certs/es/es.key /certs/es/es.crt /certs/ca/ca.crt'])
    verify('container', value['helper'], run_id)
    command(['docker', 'rm', value['helper']])
    environment = dict(os.environ, ELASTIC_PASSWORD=value['adminPassword'])
    command(['docker', 'run', '-d', '--name', name, *labels, '--platform', 'linux/' + arch,
             '--memory', '3g', '-p', '127.0.0.1::9200', '-e', 'ELASTIC_PASSWORD',
             '-e', 'ES_JAVA_OPTS=-Xms1g -Xmx1g',
             '--mount', 'type=bind,source=' + str(ROOT / 'deploy/dev/es-probe/elasticsearch.yml') + ',target=/usr/share/elasticsearch/config/elasticsearch.yml,readonly',
             '--mount', 'type=volume,source=' + name + '-certs,target=/usr/share/elasticsearch/config/certs,readonly',
             '--mount', 'type=volume,source=' + name + '-data,target=/usr/share/elasticsearch/data', image], environment=environment)
    endpoint = command(['docker', 'port', name, '9200/tcp'])
    if not re.fullmatch(r'127\.0\.0\.1:[1-9][0-9]{0,4}', endpoint):
        raise RuntimeError('M405_ES_MUST_BIND_LOOPBACK')
    value['url'] = 'https://' + endpoint
    private_json(PRIVATE, value)
    wait_ready(value)
    request(value, 'PUT', '/_security/role/m405_master', master_role(), admin=True)
    request(value, 'POST', '/_security/user/m405_master', {
        'password': value['password'], 'roles': ['m405_master'],
        'full_name': 'TEST ONLY M4-05 master projection',
    }, admin=True)
    request(value, 'GET', '/')
    value['phase'] = 'READY'
    private_json(PRIVATE, value)
    print('M4-05 dedicated TLS ES 9.5.4 ready; private account metadata retained')


def start():
    value = state()
    command(['docker', 'start', value['container']])
    endpoint = command(['docker', 'port', value['container'], '9200/tcp'])
    if not re.fullmatch(r'127\.0\.0\.1:[1-9][0-9]{0,4}', endpoint) or int(endpoint.rsplit(':', 1)[1]) > 65535:
        raise RuntimeError('M405_ES_MUST_BIND_LOOPBACK')
    if not re.fullmatch(r'https://127\.0\.0\.1:[1-9][0-9]{0,4}', value['url']):
        raise RuntimeError('M405_ES_RETAINED_ADDRESS_INVALID')
    # Docker may remap an ephemeral host port after a daemon restart. Trust
    # remains the same owned container, volumes, CA and authenticated identity.
    value['url'] = 'https://' + endpoint
    wait_ready(value)
    request(value, 'GET', '/')
    private_json(PRIVATE, value)
    print('M4-05 original ES container and data volume resumed without initialization')


def stop():
    value = state()
    command(['docker', 'stop', '--time', '30', value['container']], timeout=60)
    if command(['docker', 'inspect', '--format', '{{.State.Running}}', value['container']]) != 'false':
        raise RuntimeError('M405_ES_STOP_NOT_CONFIRMED')
    print('M4-05 owned ES stopped; original data and TLS identity retained')


def repair_access():
    """Upgrade only this owned fixture's known master role; keep its account/data."""
    value = state()
    original_private = PRIVATE.read_bytes()
    current = request(value, 'GET', '/_security/role/m405_master', admin=True)['m405_master']
    before = canonical_role(current)
    prior = master_role()
    prior['indices'][-1]['privileges'] = ['create_doc', 'read', 'view_index_metadata']
    if before not in (canonical_role(master_role(False)), canonical_role(prior), canonical_role(master_role())):
        raise RuntimeError('M405_ES_ROLE_NOT_OWNED')
    users = request(value, 'GET', '/_security/user/m405_master', admin=True)
    if (set(users) != {'m405_master'} or users['m405_master'].get('roles') != ['m405_master']
            or users['m405_master'].get('enabled') is not True):
        raise RuntimeError('M405_ES_USER_IDENTITY_CHANGED')
    if before != canonical_role(master_role()):
        request(value, 'PUT', '/_security/role/m405_master', master_role(), admin=True)
    after = canonical_role(request(value, 'GET', '/_security/role/m405_master', admin=True)['m405_master'])
    if after != canonical_role(master_role()):
        raise RuntimeError('M405_ES_ROLE_READBACK_FAILED')
    streams = request(value, 'GET', '/_data_stream/cdn-monitor-result')
    backing = [row['index_name'] for stream in streams['data_streams'] for row in stream['indices']]
    privilege_names = ['create', 'create_doc', 'read', 'view_index_metadata', 'index', 'write', 'delete', 'manage', 'maintenance', 'create_index']
    check = request(value, 'POST', '/_security/user/_has_privileges',
                    {'index': [{'names': backing + ['.ds-cdn-m405-unrelated-000001'], 'privileges': privilege_names}]})
    allowed = {'index', 'create', 'create_doc', 'read', 'view_index_metadata'}
    for index in backing:
        if check['index'][index] != {name: name in allowed for name in privilege_names}:
            raise RuntimeError('M405_ES_BACKING_PRIVILEGES_INVALID')
    if any(check['index']['.ds-cdn-m405-unrelated-000001'].values()):
        raise RuntimeError('M405_ES_UNRELATED_BACKING_ACCESS')
    if PRIVATE.read_bytes() != original_private:
        raise RuntimeError('M405_ES_USER_MATERIAL_CHANGED')
    receipt = {'task': TASK, 'runId': value['runId'], 'role': 'm405_master',
               'addedPattern': '.ds-cdn-monitor-result-*', 'backingIndices': backing,
               'privileges': check['index'], 'sameAccountAndCredentials': True,
               'beforeSHA256': hashlib.sha256(json.dumps(before, sort_keys=True).encode()).hexdigest(),
               'afterSHA256': hashlib.sha256(json.dumps(after, sort_keys=True).encode()).hexdigest(),
               'noProjectionSeedReplayOrDocumentMutation': True}
    private_json(DIRECTORY / 'role-repair.json', receipt)
    print(json.dumps(receipt, ensure_ascii=False))


def renew_trust():
    """Renew one TEST ONLY leaf; retain original issuers, keys and store identity."""
    value = state()
    if command(['docker', 'inspect', '--format', '{{.State.Running}}', value['container']]) != 'false':
        raise RuntimeError('M405_ES_STOP_BEFORE_RENEWAL')
    certs = DIRECTORY / 'certs'
    if DIRECTORY.resolve() != DIRECTORY or certs.resolve() != certs or not certs.is_dir():
        raise RuntimeError('M405_ES_RETAINED_TRUST_REQUIRED')
    retained = {}
    for name in ('ca.crt', 'ca.key', 'es.key', 'extensions.cnf'):
        path = certs / name
        if path.is_symlink() or not path.is_file() or path.stat().st_mode & 0o777 != 0o600:
            raise RuntimeError('M405_ES_RETAINED_TRUST_REQUIRED')
        retained[name] = path.read_bytes()
    leaf = certs / 'es.crt'
    if leaf.is_symlink() or not leaf.is_file() or leaf.stat().st_mode & 0o777 != 0o600:
        raise RuntimeError('M405_ES_RETAINED_LEAF_REQUIRED')
    original_san = command(['openssl', 'x509', '-in', str(leaf), '-noout', '-ext', 'subjectAltName'])
    original_public = command(['openssl', 'x509', '-in', str(leaf), '-noout', '-pubkey'])
    base = ['docker', 'run', '--rm', '--pull', 'never', '--platform', 'linux/' + value['arch'],
            '--name', value['container'] + '-renew-trust', '--network', 'none', '--read-only',
            '--cap-drop', 'ALL', '--security-opt', 'no-new-privileges', '--user', '1000:0',
            '--label', 'cdn-go.e2e.run=' + value['runId'], '--label', 'cdn-go.e2e.task=' + TASK,
            '--label', 'cdn-go.e2e.fixture=es-trust-renewal']
    mount = 'type=volume,source=' + value['container'] + '-certs,target=/certs'
    read_material = [*base, '--mount', mount + ',readonly', '--entrypoint', 'bash', value['image'],
                     '-euc', 'test ! -L /certs/ca/ca.crt; test ! -L /certs/es/es.key; sha256sum /certs/ca/ca.crt /certs/es/es.key']
    material_before = command(read_material)
    expected = '\n'.join(hashlib.sha256(retained[name]).hexdigest() + '  ' + target for name, target in
                         (('ca.crt', '/certs/ca/ca.crt'), ('es.key', '/certs/es/es.key')))
    if material_before != expected:
        raise RuntimeError('M405_ES_VOLUME_TRUST_IDENTITY_CHANGED')
    with tempfile.TemporaryDirectory(prefix='.renew-trust-', dir=DIRECTORY) as temporary:
        request_file, renewed = Path(temporary) / 'es.csr', Path(temporary) / 'es.crt'
        command(['openssl', 'req', '-new', '-key', str(certs / 'es.key'), '-subj', '/CN=es', '-out', str(request_file)])
        command(['openssl', 'x509', '-req', '-in', str(request_file), '-CA', str(certs / 'ca.crt'),
                 '-CAkey', str(certs / 'ca.key'), '-set_serial', str(time.time_ns()), '-days', '7', '-sha256',
                 '-extfile', str(certs / 'extensions.cnf'), '-out', str(renewed)])
        command(['openssl', 'verify', '-CAfile', str(certs / 'ca.crt'), str(renewed)])
        if (command(['openssl', 'x509', '-in', str(renewed), '-noout', '-ext', 'subjectAltName']) != original_san
                or command(['openssl', 'x509', '-in', str(renewed), '-noout', '-pubkey']) != original_public):
            raise RuntimeError('M405_ES_LEAF_IDENTITY_CHANGED')
        raw = renewed.read_text()
        write_leaf = [*base, '-i', '--mount', mount, '--entrypoint', 'bash', value['image'], '-euc',
                      'test -d /certs/es; test ! -L /certs/es; test -f /certs/es/es.crt; test ! -L /certs/es/es.crt; '
                      'test ! -e /certs/es/.m405-renewed.crt; umask 077; cat > /certs/es/.m405-renewed.crt; '
                      'test -s /certs/es/.m405-renewed.crt; chmod 0600 /certs/es/.m405-renewed.crt; '
                      'mv /certs/es/.m405-renewed.crt /certs/es/es.crt']
        command(write_leaf, input_text=raw)
        if command(read_material) != material_before:
            raise RuntimeError('M405_ES_VOLUME_TRUST_IDENTITY_CHANGED')
        actual = command([*base, '--mount', mount + ',readonly', '--entrypoint', 'bash', value['image'],
                          '-euc', 'cat /certs/es/es.crt'])
        if actual != raw.strip():
            raise RuntimeError('M405_ES_LEAF_READBACK_FAILED')
        renewed.chmod(0o600)
        renewed.replace(leaf)
    if any((certs / name).read_bytes() != raw for name, raw in retained.items()):
        raise RuntimeError('M405_ES_RETAINED_TRUST_CHANGED')
    print('M405 TEST ONLY ES leaf renewed and read back; original CA, leaf key, SAN, credentials and data retained')


def snapshot():
    value = state()
    result = request(value, 'GET', '/cdn-monitor-result/_search?size=0&track_total_hits=true')
    streams = request(value, 'GET', '/_data_stream/cdn-monitor-result')
    receipt = {'task': TASK, 'runId': value['runId'],
               'version': request(value, 'GET', '/')['version']['number'],
               'monitorResults': result['hits']['total']['value'],
               'dataStreams': [{'name': item['name'], 'generation': item['generation'],
                                'indices': [index['index_name'] for index in item['indices']]}
                               for item in streams['data_streams']]}
    private_json(DIRECTORY / 'readback.json', receipt)
    print(json.dumps(receipt, ensure_ascii=False))


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('action', choices=('prepare', 'start', 'stop', 'snapshot', 'renew-trust', 'repair-access'))
    args = parser.parse_args()
    try:
        {'prepare': prepare, 'start': start, 'stop': stop, 'snapshot': snapshot,
         'renew-trust': renew_trust, 'repair-access': repair_access}[args.action]()
    except (OSError, ValueError, KeyError, RuntimeError, subprocess.SubprocessError) as error:
        print(str(error) if isinstance(error, RuntimeError) else 'M405_ES_OPERATION_FAILED', file=sys.stderr)
        sys.exit(1)
