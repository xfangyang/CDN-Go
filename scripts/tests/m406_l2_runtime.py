#!/usr/bin/env python3
"""M4-06 fresh control-plane stores and native browser services, never historical data."""
import argparse
import base64
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import signal
import socket
import ssl
import subprocess
import sys
import tempfile
import time
import urllib.request
from urllib.parse import urlsplit

from m402_dns_runtime import database_source, private_json, run

ROOT = Path(__file__).resolve().parents[2]
FINAL = Path(os.environ.get('CDN_M406_FINAL_DIR', ROOT / 'frontend/admin/vue-vben/.cache/review/M4-06-final'))
SOURCE = Path(os.environ.get('CDN_M406_SOURCE_ROOT', ROOT))
UI = FINAL / 'ui'
LOGS = Path(os.environ.get('CDN_M406_LOGS_DIR', ROOT / 'dist/validation/M4-06'))
PG_IMAGE = 'postgres:17.11-alpine@sha256:b0f9560a2de083e2cc7382e75f808c7381a32852a7ec49117deedb300e552b24'
REDIS_IMAGE = 'redis:7.2.16-alpine@sha256:29e8589c3f9ba699b5f7aa4b3c7733c58852a3626439e619aa0ee78de08c6ca0'


def ownership():
    state = json.loads((FINAL / 'ownership.json').read_text())
    if state.get('task') != 'M4-06' or not re.fullmatch('[a-f0-9]{24}', state['runId']):
        raise RuntimeError('invalid M406 group identity')
    if not (FINAL / 'PENDING').is_file() and not (FINAL / 'UI_SUCCESS').is_file():
        raise RuntimeError('M406 group marker required')
    prefix = 'cdn-go-e2e-' + state['runId']
    expected = {prefix + '-postgres', prefix + '-redis'}
    if set(state['containers']) != expected or set(state['volumes']) != {name + '-data' for name in expected}:
        raise RuntimeError('M406 resource inventory mismatch')
    for kind, names in (('container', state['containers']), ('volume', state['volumes'])):
        for name in names:
            flag = '{{index .Config.Labels "cdn-go.e2e.run"}}|{{index .Config.Labels "cdn-go.e2e.task"}}' if kind == 'container' else '{{index .Labels "cdn-go.e2e.run"}}|{{index .Labels "cdn-go.e2e.task"}}'
            command = ['docker', 'inspect'] if kind == 'container' else ['docker', 'volume', 'inspect']
            if run([*command, '--format', flag, name], text=True).strip() != state['runId'] + '|M4-06':
                raise RuntimeError('M406 ownership labels changed')
    return state


def address(name, port):
    value = run(['docker', 'port', name, str(port) + '/tcp'], text=True).strip()
    if not re.fullmatch(r'127\.0\.0\.1:[1-9][0-9]{0,4}', value):
        raise RuntimeError('M406 database endpoints must stay loopback-only')
    return value


def wait_pg(name):
    deadline = time.monotonic() + 30
    while subprocess.run(['docker', 'exec', name, 'pg_isready', '-h', '127.0.0.1', '-U', 'e2e'], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode:
        if time.monotonic() >= deadline:
            raise RuntimeError('M406 PostgreSQL did not become ready')
        time.sleep(.25)


def prepare_stores():
    if FINAL.exists():
        raise RuntimeError('M406 fixture exists; reuse instead of preparing again')
    for port in (7852, 7853, 7854, 7855):
        with socket.socket() as probe:
            probe.bind(('127.0.0.1', port))
    FINAL.mkdir(mode=0o700, parents=True)
    UI.mkdir(mode=0o700)
    LOGS.mkdir(parents=True, exist_ok=True)
    (FINAL / 'PENDING').write_text('M4-06 directed validation; no live DNS or VM evidence\n')
    state = {'task': 'M4-06', 'runId': secrets.token_hex(12), 'containers': [], 'volumes': []}
    private_json(FINAL / 'ownership.json', state)
    for kind, port, image, options in (
        ('postgres', 5432, PG_IMAGE, ['-e', 'POSTGRES_USER=e2e', '-e', 'POSTGRES_PASSWORD=FAKE_M406_POSTGRES', '-e', 'POSTGRES_DB=cdn_go_e2e']),
        ('redis', 6379, REDIS_IMAGE, []),
    ):
        name = 'cdn-go-e2e-' + state['runId'] + '-' + kind
        volume = name + '-data'
        run(['docker', 'volume', 'create', '--label', 'cdn-go.e2e.run=' + state['runId'], '--label', 'cdn-go.e2e.task=M4-06', volume])
        state['volumes'].append(volume)
        private_json(FINAL / 'ownership.json', state)
        command = ['docker', 'run', '-d', '--name', name, '--label', 'cdn-go.e2e.run=' + state['runId'], '--label', 'cdn-go.e2e.task=M4-06', '-p', '127.0.0.1::' + str(port), '--mount', 'type=volume,source=' + volume + ',target=' + ('/var/lib/postgresql/data' if kind == 'postgres' else '/data'), *options, image]
        if kind == 'redis':
            command += ['redis-server', '--appendonly', 'yes']
        run(command)
        state['containers'].append(name)
        private_json(FINAL / 'ownership.json', state)
    finish_stores()


def finish_stores():
    state = ownership()
    if any((FINAL / name).exists() for name in ('dependencies.json', 'ui-dependencies.json', 'UI_SUCCESS')) or (UI / 'reuse.json').exists():
        raise RuntimeError('M406 stores already finalized; do not repeat preparation')
    pg = next(n for n in state['containers'] if n.endswith('-postgres'))
    redis = next(n for n in state['containers'] if n.endswith('-redis'))
    wait_pg(pg)
    pg_address, redis_address = address(pg, 5432), address(redis, 6379)
    for database in ('cdn_go_m406_ui', 'cdn_go_m406_license', 'cdn_go_m406_tests'):
        exists = run(['docker', 'exec', pg, 'psql', '-U', 'e2e', '-d', 'cdn_go_e2e', '-XqAt', '-c', "SELECT datname FROM pg_database WHERE datname='" + database + "'"], text=True).strip()
        if exists:
            tables = run(['docker', 'exec', pg, 'psql', '-U', 'e2e', '-d', database, '-XqAt', '-c', "SELECT count(*) FROM information_schema.tables WHERE table_schema='public'"], text=True).strip()
            if tables != '0':
                raise RuntimeError('only an empty uninitialized M406 store may resume preparation')
        else:
            run(['docker', 'exec', pg, 'createdb', '-U', 'e2e', database])
    for file, database in (('dependencies.json', 'cdn_go_m406_tests'), ('ui-dependencies.json', 'cdn_go_m406_ui')):
        private_json(FINAL / file, {'task': 'M4-06', 'runId': state['runId'], 'postgresContainer': pg,
            'redisContainer': redis, 'redisAddress': redis_address, 'database': database,
            'dsn': 'postgres://e2e:FAKE_M406_POSTGRES@' + pg_address + '/' + database + '?sslmode=disable'})
    print('M406 fresh owned PG/Redis ready; historical stores unchanged')


def initialize():
    ownership()
    if (UI / 'reuse.json').exists() or (FINAL / 'UI_SUCCESS').exists():
        raise RuntimeError('initialized fixture must be reused, never initialized twice')
    env = {k: v for k, v in os.environ.items() if not k.startswith(('CDN_', 'GOWIND_', 'AUDIT_'))}
    env.update(CDN_M406_UI_DIR=str(UI), CDN_M406_SOURCE_ROOT=str(SOURCE), CDN_M406_BINARY_DIR=str(UI / 'run'), CDN_M406_DEPENDENCIES=str(FINAL / 'ui-dependencies.json'))
    with (LOGS / 'ui-prepare.log').open('w') as log:
        result = subprocess.run(['go', 'test', '-tags=integration,m406_review', '-p', '1', '-count=1', '-timeout=15m', '-run', '^TestM406PrepareBrowserFixture$', './tools/e2e'], cwd=SOURCE / 'backend', env=env, stdout=log, stderr=subprocess.STDOUT, check=False)
    if result.returncode:
        raise RuntimeError('M406 initialization failed; inspect ui-prepare.log and retain ownership receipt')
    print('M406 fresh TLS/identity/activation initialized; no task daemon or DNS effects')


def rebuild_master():
    ownership()
    if (FINAL / 'services.pid').exists():
        raise RuntimeError('stop M406 services before replacing its binary')
    state = json.loads((UI / 'reuse.json').read_text())
    binary = UI / 'run/cdn-master'
    if state['services']['master HTTPS api']['command'] != str(binary):
        raise RuntimeError('M406 master binary scope changed')
    signing = UI / 'license-test-only-signing.pem'
    before = signing.read_bytes()
    der = run(['openssl', 'pkey', '-in', str(signing), '-pubout', '-outform', 'DER'])
    if len(der) != 44 or der[:12] != bytes.fromhex('302a300506032b6570032100'):
        raise RuntimeError('M406 Ed25519 public key identity required')
    public = base64.urlsafe_b64encode(der[-32:]).decode().rstrip('=')
    with tempfile.TemporaryDirectory(prefix='.m406-build-', dir=UI / 'run') as directory:
        target = Path(directory) / 'cdn-master'
        with (LOGS / ('master-rebuild-' + str(time.time_ns()) + '.log')).open('w') as log:
            result = subprocess.run(['go', 'build', '-tags=development', '-trimpath',
                '-ldflags=-X cdn-go/pkg/licenseclient.VerificationKey=' + public,
                '-o', str(target), './app/admin/service/cmd/server'], cwd=SOURCE / 'backend',
                stdout=log, stderr=subprocess.STDOUT, check=False)
        if result.returncode:
            raise RuntimeError('M406 retained master rebuild failed; inspect build log')
        if signing.read_bytes() != before:
            raise RuntimeError('M406 original test signing identity changed')
        previous = hashlib.sha256(binary.read_bytes()).hexdigest()
        target.chmod(0o700)
        target.replace(binary)
    private_json(FINAL / ('master-rebuild-' + str(time.time_ns()) + '.json'),
                 {'before': previous, 'after': hashlib.sha256(binary.read_bytes()).hexdigest(),
                  'identity': 'original TEST ONLY verification key; no data or initialization operations'})
    print('M406 master rebuilt with current portals and original verification identity; data preserved')


def refresh_endpoints():
    state = ownership()
    pg = next(n for n in state['containers'] if n.endswith('-postgres'))
    redis = next(n for n in state['containers'] if n.endswith('-redis'))
    pg_address, redis_address = address(pg, 5432), address(redis, 6379)
    for name, database in (('dependencies.json', 'cdn_go_m406_tests'), ('ui-dependencies.json', 'cdn_go_m406_ui')):
        path = FINAL / name
        deps = json.loads(path.read_text())
        old = urlsplit(deps['dsn'])
        if old.hostname != '127.0.0.1' or old.path != '/' + database or deps['runId'] != state['runId']:
            raise RuntimeError('M406 dependency identity mismatch')
        deps['dsn'] = old._replace(netloc=old.netloc.rsplit('@', 1)[0] + '@' + pg_address).geturl()
        deps['redisAddress'] = redis_address
        private_json(path, deps)
    if not (UI / 'reuse.json').exists():
        return
    reuse = json.loads((UI / 'reuse.json').read_text())
    if reuse['runId'] != state['runId']:
        raise RuntimeError('M406 service group identity changed')
    for service in reuse['services'].values():
        config = Path(service['args'][service['args'].index('--conf') + 1]) / 'fixture.yaml'
        raw = config.read_text()
        old = database_source(raw)
        if old.hostname != '127.0.0.1' or old.path not in ('/cdn_go_m406_ui', '/cdn_go_m406_license'):
            raise RuntimeError('M406 service database scope changed')
        updated = old._replace(netloc=old.netloc.rsplit('@', 1)[0] + '@' + pg_address).geturl()
        raw = raw.replace(json.dumps(old.geturl()), json.dumps(updated))
        raw = re.sub(r'(\n  redis:\n    addr: )[^\n]+', lambda m: m[1] + json.dumps(redis_address), raw)
        raw = re.sub(r'(\n    uri: )"redis://127\.0\.0\.1:[0-9]+/1"', lambda m: m[1] + json.dumps('redis://' + redis_address + '/1'), raw)
        config.write_text(raw)
        config.chmod(0o600)
        for key in ('CDN_LICENSE_REDIS_ADDR', 'CDN_LICENSE_TASK_REDIS_URI'):
            if key in service['environment']:
                service['environment'][key] = redis_address if key.endswith('_ADDR') else 'redis://' + redis_address + '/2'
    private_json(UI / 'reuse.json', reuse)


def stores(start):
    state = ownership()
    if (FINAL / 'services.pid').exists():
        raise RuntimeError('stop M406 services before changing store state')
    for name in state['containers']:
        run(['docker', 'start' if start else 'stop', name])
    if start:
        wait_pg(next(n for n in state['containers'] if n.endswith('-postgres')))
        refresh_endpoints()
    print('M406 owned stores ' + ('started with original identity' if start else 'stopped; volumes retained'))


def serve():
    state = ownership()
    (UI / 'reuse.json').read_text()
    if (FINAL / 'services.pid').exists():
        raise RuntimeError('M406 service supervisor marker already exists')
    private_json(FINAL / 'services.pid', {'pid': os.getpid(), 'runId': state['runId']})
    processes, logs = [], []
    def stop(_signal, _frame):
        raise KeyboardInterrupt
    signal.signal(signal.SIGINT, stop)
    signal.signal(signal.SIGTERM, stop)
    try:
        for name in ('license api', 'master HTTPS api'):
            log = (LOGS / (name.replace(' ', '-') + '.log')).open('a')
            logs.append(log)
            processes.append(subprocess.Popen([sys.executable, str(ROOT / 'scripts/e2e/reuse.py'), str(UI), name], cwd=SOURCE, stdout=log, stderr=subprocess.STDOUT, start_new_session=True))
        context = ssl.create_default_context(cafile=str(UI / 'test-only-browser-ca.pem'))
        deadline = time.monotonic() + 60
        while True:
            if any(p.poll() is not None for p in processes):
                raise RuntimeError('M406 service exited; inspect owned logs')
            try:
                with urllib.request.urlopen('https://localhost:7852/api/admin/v1/captcha', context=context, timeout=3) as response:
                    if response.status == 200:
                        break
            except OSError:
                pass  # Bounded startup only; failures retain logs and child exit status.
            if time.monotonic() >= deadline:
                raise RuntimeError('M406 service startup timed out')
            time.sleep(.25)
        print('READY: https://localhost:7852/admin/', flush=True)
        while all(p.poll() is None for p in processes):
            stop_path = FINAL / 'services.stop'
            if stop_path.exists():
                if json.loads(stop_path.read_text()) == json.loads((FINAL / 'services.pid').read_text()):
                    raise KeyboardInterrupt
                raise RuntimeError('M406 stop request identity mismatch')
            time.sleep(1)
        raise RuntimeError('M406 service stopped unexpectedly')
    except KeyboardInterrupt:
        pass
    finally:
        signal.signal(signal.SIGINT, signal.SIG_IGN)
        signal.signal(signal.SIGTERM, signal.SIG_IGN)
        for process in reversed(processes):
            if process.poll() is None:
                os.killpg(process.pid, signal.SIGTERM)
                try:
                    process.wait(timeout=15)
                except subprocess.TimeoutExpired:
                    os.killpg(process.pid, signal.SIGKILL)
                    process.wait(timeout=5)
        for log in logs:
            log.close()
        (FINAL / 'services.pid').unlink()
        (FINAL / 'services.stop').unlink(missing_ok=True)


def stop_services():
    state = ownership()
    path = FINAL / 'services.pid'
    if not path.exists():
        raise RuntimeError('M406 supervisor receipt missing; refusing arbitrary process selection')
    receipt = json.loads(path.read_text())
    if receipt['runId'] != state['runId']:
        raise RuntimeError('M406 supervisor identity changed')
    # Only this supervisor consumes the request; never signal a possibly reused PID.
    private_json(FINAL / 'services.stop', receipt)
    deadline = time.monotonic() + 25
    while path.exists():
        if time.monotonic() >= deadline:
            raise RuntimeError('M406 supervisor did not finish; inspect process log')
        time.sleep(.1)
    print('M406 owned services stopped')


def renew_trust():
    """Renew only TEST ONLY leaves with retained CAs; keep monitor pin and identities."""
    ownership()
    if (FINAL / 'services.pid').exists():
        raise RuntimeError('stop M406 services before renewing TEST ONLY leaves')
    endpoints = [('127.0.0.1', (7852, 7853, 7854, 7855))]
    for address, ports in endpoints:
        for port in ports:
            with socket.socket() as check:
                check.settimeout(.25)
                if check.connect_ex((address, port)) == 0:
                    raise RuntimeError('stop owned M406 services/daemons before renewing TEST ONLY leaves')
    directories = [UI / 'master-tls', UI / 'license-tls']
    for directory in directories:
        for name in ('test-only-ca.pem', 'test-only-ca-key.pem', 'test-only-key.pem', 'test-only-cert.pem'):
            file = directory / name
            if not file.is_file() or file.is_symlink():
                raise RuntimeError('M406 retained CA/leaf identity required before any renewal')
    identities = {}
    for pattern in ('*test-only*keys.json', '*test-only*signing.pem', '*test-only*.key'):
        for file in UI.glob(pattern):
            identities[file] = file.read_bytes()
    lock = UI / '.m406-renew-trust.lock'
    lock.mkdir(mode=0o700)
    try:
        for directory in directories:
            ca = directory / 'test-only-ca.pem'
            issuer = directory / 'test-only-ca-key.pem'
            key = directory / 'test-only-key.pem'
            ca_before, issuer_before, key_before = ca.read_bytes(), issuer.read_bytes(), key.read_bytes()
            spki_before = run(['openssl', 'pkey', '-in', str(key), '-pubout', '-outform', 'DER'])
            san = run(['openssl', 'x509', '-in', str(directory / 'test-only-cert.pem'), '-noout', '-ext', 'subjectAltName'], text=True)
            sans = ''.join(san.splitlines()[1:]).replace('IP Address:', 'IP:').replace(' ', '')
            if not sans or any(not re.fullmatch(r'(?:DNS:[A-Za-z0-9.*-]+|IP:[A-Fa-f0-9:.]+)', name) for name in sans.split(',')):
                raise RuntimeError('M406 certificate SAN scope changed unexpectedly')
            with tempfile.TemporaryDirectory(prefix='.m406-tls-', dir=UI) as temporary:
                temporary = Path(temporary)
                request, leaf, extensions = temporary / 'request.pem', temporary / 'cert.pem', temporary / 'extensions.cnf'
                run(['openssl', 'req', '-new', '-key', str(key), '-subj', '/CN=TEST ONLY M406 local fixture', '-out', str(request)])
                extensions.write_text('basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature\nextendedKeyUsage=serverAuth\nsubjectKeyIdentifier=hash\nauthorityKeyIdentifier=keyid,issuer\nsubjectAltName=' + sans + '\n')
                run(['openssl', 'x509', '-req', '-in', str(request), '-CA', str(ca), '-CAkey', str(issuer), '-set_serial', str(time.time_ns()), '-days', '7', '-extfile', str(extensions), '-out', str(leaf)])
                run(['openssl', 'verify', '-CAfile', str(ca), str(leaf)])
                leaf.chmod(0o600)
                leaf.replace(directory / 'test-only-cert.pem')
            if ca.read_bytes() != ca_before or issuer.read_bytes() != issuer_before or key.read_bytes() != key_before or run(['openssl', 'pkey', '-in', str(key), '-pubout', '-outform', 'DER']) != spki_before:
                raise RuntimeError('M406 CA/pin or leaf identity changed unexpectedly')
        browser_ca = UI / 'test-only-browser-ca.pem'
        expected = (UI / 'master-tls/test-only-ca.pem').read_bytes() + (UI / 'license-tls/test-only-ca.pem').read_bytes()
        if browser_ca.read_bytes() != expected:
            raise RuntimeError('M406 existing browser CA bundle differs from retained issuers')
        if any(path.read_bytes() != value for path, value in identities.items()):
            raise RuntimeError('M406 signing or secret-store identity changed unexpectedly')
        print('M406 TEST ONLY leaves renewed; original CA bytes/pins, leaf keys/SPKI and all data identities retained')
    finally:
        lock.rmdir()


if __name__ == '__main__':
    operations = {'prepare-stores': prepare_stores, 'finish-stores': finish_stores, 'initialize': initialize,
                  'rebuild-master': rebuild_master, 'serve': serve, 'stop': stop_services, 'start-stores': lambda: stores(True),
                  'stop-stores': lambda: stores(False), 'refresh-endpoints': refresh_endpoints, 'renew-trust': renew_trust}
    parser = argparse.ArgumentParser()
    parser.add_argument('operation', choices=operations)
    operations[parser.parse_args().operation]()
