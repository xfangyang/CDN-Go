#!/usr/bin/env python3
"""Own fresh M4-04 stores and a loopback Cloudflare protocol fixture.

No historical database is copied, migrated, reset or replayed. The ordinary
API, reliable task process and native provider adapter use this isolated data.
The protocol fixture is local evidence, not live DNS-provider acceptance.
"""
import argparse
import json
import os
from pathlib import Path
import re
import secrets
import signal
import ssl
import subprocess
import sys
import tempfile
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from threading import Lock, Thread
import time
import urllib.request
from urllib.parse import parse_qs, urlsplit

from m402_dns_runtime import private_json, run

ROOT = Path(__file__).resolve().parents[2]
FINAL = ROOT / 'frontend/admin/vue-vben/.cache/review/M4-04-final'
UI = FINAL / 'ui'
LOGS = ROOT / 'dist/validation/M4-04'
PG_IMAGE = 'postgres:17.11-alpine@sha256:b0f9560a2de083e2cc7382e75f808c7381a32852a7ec49117deedb300e552b24'
REDIS_IMAGE = 'redis:7.2.16-alpine@sha256:29e8589c3f9ba699b5f7aa4b3c7733c58852a3626439e619aa0ee78de08c6ca0'


def ownership():
    state = json.loads((FINAL / 'ownership.json').read_text())
    if state.get('task') != 'M4-04' or not re.fullmatch(r'[a-f0-9]{24}', state['runId']):
        raise RuntimeError('invalid M4-04 ownership receipt')
    for name in state['containers']:
        label = run(['docker', 'inspect', '--format', '{{index .Config.Labels "cdn-go.e2e.run"}}', name], text=True).strip()
        task = run(['docker', 'inspect', '--format', '{{index .Config.Labels "cdn-go.e2e.task"}}', name], text=True).strip()
        if label != state['runId'] or task != 'M4-04' or not name.startswith('cdn-go-e2e-' + state['runId'] + '-'):
            raise RuntimeError('M4-04 container ownership mismatch')
    return state


def address(name, port):
    value = run(['docker', 'port', name, str(port) + '/tcp'], text=True).strip()
    if not re.fullmatch(r'127\.0\.0\.1:[1-9][0-9]{0,4}', value):
        raise RuntimeError('M4-04 stores must remain loopback-only')
    return value


def wait_pg(name):
    deadline = time.monotonic() + 30
    while subprocess.run(['docker', 'exec', name, 'pg_isready', '-U', 'e2e'], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode:
        if time.monotonic() >= deadline:
            raise RuntimeError('M4-04 PostgreSQL startup failed')
        time.sleep(.25)


def prepare(args):
    if FINAL.exists():
        raise RuntimeError('M4-04 candidate exists; resume it without prepare or reseeding')
    for port in (7822, 7823, 7824, 7825, 7826):
        import socket
        with socket.socket() as probe:
            probe.bind(('127.0.0.1', port))
    FINAL.mkdir(mode=0o700, parents=True)
    UI.mkdir(mode=0o700)
    LOGS.mkdir(parents=True, exist_ok=True)
    run_id = secrets.token_hex(12)
    state = {'task': 'M4-04', 'runId': run_id, 'containers': [], 'volumes': []}
    private_json(FINAL / 'ownership.json', state)
    (FINAL / 'PENDING').write_text('M4-04 local validation in progress; no live DNS or VM evidence\n')
    for kind, port, image, options in (
        ('postgres', 5432, PG_IMAGE, ['-e', 'POSTGRES_USER=e2e', '-e', 'POSTGRES_PASSWORD=FAKE_M404_POSTGRES', '-e', 'POSTGRES_DB=cdn_go_e2e']),
        ('redis', 6379, REDIS_IMAGE, []),
    ):
        name = 'cdn-go-e2e-' + run_id + '-' + kind
        volume = name + '-data'
        run(['docker', 'volume', 'create', '--label', 'cdn-go.e2e.run=' + run_id, '--label', 'cdn-go.e2e.task=M4-04', volume])
        state['volumes'].append(volume)
        private_json(FINAL / 'ownership.json', state)
        command = ['docker', 'run', '-d', '--name', name, '--label', 'cdn-go.e2e.run=' + run_id, '--label', 'cdn-go.e2e.task=M4-04', '-p', '127.0.0.1::' + str(port), '--mount', 'type=volume,source=' + volume + ',target=' + ('/var/lib/postgresql/data' if kind == 'postgres' else '/data'), *options, image]
        if kind == 'redis':
            command += ['redis-server', '--appendonly', 'yes']
        run(command)
        state['containers'].append(name)
        private_json(FINAL / 'ownership.json', state)
    pg, redis = state['containers']
    wait_pg(pg)
    pg_address, redis_address = address(pg, 5432), address(redis, 6379)
    for database in ('cdn_go_m404_ui', 'cdn_go_m404_license', 'cdn_go_m404_tests'):
        run(['docker', 'exec', pg, 'createdb', '-U', 'e2e', database])
    base = {'runId': run_id, 'postgresContainer': pg, 'redisContainer': redis, 'redisAddress': redis_address}
    dsn = 'postgres://e2e:FAKE_M404_POSTGRES@' + pg_address + '/'
    for file, database in (('dependencies.json', 'cdn_go_m404_tests'), ('ui-dependencies.json', 'cdn_go_m404_ui')):
        private_json(FINAL / file, {**base, 'database': database, 'dsn': dsn + database + '?sslmode=disable', 'licenseDSN': dsn + 'cdn_go_m404_license?sslmode=disable'})
    private_json(FINAL / 'native-dns.json', {
        'task': 'M4-04', 'runId': run_id,
        'zones': {'FAKE_M404_ZONE': 'example.test', 'FAKE_M404_EMPTY_ZONE': 'empty.example.test'},
        'records': {}, 'creates': 0, 'updates': 0, 'deletes': 0,
        'reads': 0, 'writeAttempts': 0, 'failures': [],
    })
    env = {k: v for k, v in os.environ.items() if not k.startswith(('CDN_', 'GOWIND_', 'AUDIT_'))}
    env.update(CDN_M404_UI_DIR=str(UI), CDN_M404_BINARY_DIR=str(args.binary_dir.resolve()), CDN_M404_SOURCE_ROOT=str(args.source_root.resolve()), CDN_M404_DEPENDENCIES=str(FINAL / 'ui-dependencies.json'))
    with (LOGS / 'ui-prepare.log').open('w') as log:
        result = subprocess.run(['go', 'test', '-tags=integration,m404_review', '-count=1', '-run', '^TestM404PrepareBrowserFixture$', './tools/e2e'], cwd=args.source_root / 'backend', env=env, stdout=log, stderr=subprocess.STDOUT)
    if result.returncode:
        raise RuntimeError('M4-04 fresh initialization failed; inspect ui-prepare.log')
    print('prepared fresh M4-04 databases, TEST ONLY identity/license and owned native-protocol state')


def native_server():
    receipt = ownership()
    path = FINAL / 'native-dns.json'
    lock = Lock()

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *_):
            pass  # Request bodies, authorization and control values never enter logs.

        def respond(self, status, value):
            body = json.dumps(value).encode()
            self.send_response(status)
            self.send_header('Content-Type', 'application/json')
            self.send_header('Content-Length', str(len(body)))
            self.end_headers()
            try:
                self.wfile.write(body)
            except (BrokenPipeError, ConnectionResetError):
                pass  # A browser network-abort scenario can disconnect this local test response.

        def payload(self):
            return json.loads(self.rfile.read(int(self.headers.get('Content-Length', '0'))) or b'{}')

        def dispatch(self):
            query = urlsplit(self.path)
            if query.path == '/__m404_control':
                if self.command != 'POST':
                    self.respond(405, {'error': 'test control requires POST'})
                    return
                value = self.payload()
                if value.get('runId') != receipt['runId']:
                    self.respond(403, {'error': 'test fixture ownership mismatch'})
                    return
                with lock:
                    state = json.loads(path.read_text())
                    operation = value.get('operation')
                    if operation == 'stop-runtime':
                        self.respond(200, {'stopping': True})
                        os.kill(os.getpid(), signal.SIGTERM)
                        return
                    if operation == 'upsert-native':
                        record = value['record']
                        if not record['id'].startswith('FAKE_M404_') or record['zone_id'] not in state['zones']:
                            self.respond(400, {'error': 'obvious fake native identity required'})
                            return
                        state['records'][record['id']] = record
                    elif operation == 'fail-next':
                        state['failures'].append({'method': value['method'], 'name': value.get('name', ''), 'remaining': value.get('count', 1), 'status': value.get('status', 403)})
                    elif operation == 'clear-failures':
                        state['failures'] = []
                    elif operation != 'snapshot':
                        self.respond(400, {'error': 'unknown test control operation'})
                        return
                    private_json(path, state)
                self.respond(200, state)
                return
            if not self.headers.get('Authorization', '').startswith('Bearer FAKE_M404_'):
                self.respond(403, {'success': False, 'errors': [{'code': 10000}], 'result': []})
                return
            parts = query.path.strip('/').split('/')
            with lock:
                state = json.loads(path.read_text())
                if self.command == 'GET':
                    state['reads'] += 1
                else:
                    state['writeAttempts'] += 1
                result = []
                if self.command == 'GET' and parts == ['client', 'v4', 'zones']:
                    name = parse_qs(query.query).get('name', [''])[0]
                    result = [{'id': key, 'name': domain} for key, domain in state['zones'].items() if not name or domain == name]
                elif len(parts) in (5, 6) and parts[:3] == ['client', 'v4', 'zones'] and parts[4] == 'dns_records' and parts[3] in state['zones']:
                    zone = parts[3]
                    native_id = parts[5] if len(parts) == 6 else ''
                    body = self.payload() if self.command in ('POST', 'PATCH') else {}
                    current = state['records'].get(native_id, {})
                    name = body.get('name', current.get('name', ''))
                    for failure in state['failures']:
                        if failure['remaining'] > 0 and failure['method'] == self.command and (not failure['name'] or failure['name'] == name):
                            failure['remaining'] -= 1
                            private_json(path, state)
                            status = failure.get('status', 403)
                            self.respond(status, {'success': False, 'errors': [{'code': 9109 if status == 403 else 1001}], 'result': []})
                            return
                    if self.command == 'GET':
                        if native_id:
                            result = state['records'].get(native_id)
                            if not result:
                                private_json(path, state)
                                self.respond(404, {'success': False, 'errors': [{'code': 81044}], 'result': []})
                                return
                        else:
                            result = [r for r in state['records'].values() if r['zone_id'] == zone]
                    elif self.command == 'POST':
                        state['creates'] += 1
                        native_id = 'FAKE_M404_CREATED_' + str(state['creates'])
                        state['records'][native_id] = {'id': native_id, 'zone_id': zone, **body}
                        result = state['records'][native_id]
                    elif self.command == 'PATCH' and current.get('zone_id') == zone:
                        state['updates'] += 1
                        current.update(body)
                        result = current
                    elif self.command == 'DELETE' and current.get('zone_id') == zone:
                        state['deletes'] += 1
                        state['records'].pop(native_id)
                        result = {'id': native_id}
                    else:
                        private_json(path, state)
                        self.respond(404, {'success': False, 'errors': [{'code': 81044}], 'result': []})
                        return
                else:
                    self.respond(404, {'error': 'unexpected native protocol target'})
                    return
                private_json(path, state)
            self.respond(200, {'success': True, 'errors': [], 'result': result, 'result_info': {'page': 1, 'total_pages': 1, 'total_count': len(result) if isinstance(result, list) else 1}})

        do_GET = do_POST = do_PATCH = do_DELETE = dispatch

    server = ThreadingHTTPServer(('127.0.0.1', 7826), Handler)
    Thread(target=server.serve_forever, daemon=True).start()
    return server


def stores(start):
    state = ownership()
    for name in state['containers']:
        run(['docker', 'start' if start else 'stop', name])
    if start:
        wait_pg(next(n for n in state['containers'] if n.endswith('-postgres')))
        refresh_endpoints()
    print('M4-04 stores ' + ('started' if start else 'stopped; final owned volumes retained'))


def stop_runtime():
    state = ownership()
    body = json.dumps({'operation': 'stop-runtime', 'runId': state['runId']}).encode()
    request = urllib.request.Request('http://127.0.0.1:7826/__m404_control', data=body, headers={'Content-Type': 'application/json'})
    with urllib.request.urlopen(request, timeout=3) as response:
        if response.status != 200 or json.load(response) != {'stopping': True}:
            raise RuntimeError('M4-04 owned runtime did not accept shutdown')
    import socket
    deadline = time.monotonic() + 30
    while True:
        listening = False
        for port in (7822, 7823, 7824, 7825, 7826):
            with socket.socket() as probe:
                listening = listening or probe.connect_ex(('127.0.0.1', port)) == 0
        if not listening:
            break
        if time.monotonic() >= deadline:
            raise RuntimeError('M4-04 runtime shutdown timed out; owned listeners remain')
        time.sleep(.25)
    print('M4-04 owned runtime shut down; API/license/native listeners closed')


def refresh_endpoints():
    state = ownership()
    pg, redis = state['containers']
    pg_address, redis_address = address(pg, 5432), address(redis, 6379)
    for filename, database in (('dependencies.json', 'cdn_go_m404_tests'), ('ui-dependencies.json', 'cdn_go_m404_ui')):
        path = FINAL / filename
        value = json.loads(path.read_text())
        for field, expected in (('dsn', database), ('licenseDSN', 'cdn_go_m404_license')):
            original = urlsplit(value[field])
            if original.hostname != '127.0.0.1' or original.path != '/' + expected:
                raise RuntimeError('M4-04 database scope mismatch')
            value[field] = original._replace(netloc=original.netloc.rsplit('@', 1)[0] + '@' + pg_address).geturl()
        value['redisAddress'] = redis_address
        private_json(path, value)


def renew_trust():
    """Renew only disposable test TLS; retain leaf keys, SPKI and all identities."""
    ownership()
    import socket
    for port in (7822, 7825):
        with socket.socket() as probe:
            if probe.connect_ex(('127.0.0.1', port)) == 0:
                raise RuntimeError('stop M4-04 API processes before renewing TEST ONLY TLS')
    identities = {}
    for pattern in ('*test-only*keys.json', '*test-only*signing.pem', '*test-only*.key'):
        for path in UI.glob(pattern):
            identities[path] = path.read_bytes()
    leaf_public = {}
    lock = UI / '.m404-renew-trust.lock'
    lock.mkdir(mode=0o700)
    try:
        for name in ('master-tls', 'license-tls'):
            directory = UI / name
            key = directory / 'test-only-key.pem'
            if not key.is_file() or key.is_symlink():
                raise RuntimeError('existing owned TEST ONLY leaf key required')
            leaf_public[name] = run(['openssl', 'pkey', '-in', str(key), '-pubout', '-outform', 'DER'])
            with tempfile.TemporaryDirectory(prefix='.m404-tls-', dir=UI) as temporary:
                temporary = Path(temporary)
                issuer, request = temporary / 'issuer.pem', temporary / 'request.pem'
                ca, leaf, extensions = temporary / 'ca.pem', temporary / 'cert.pem', temporary / 'extensions.cnf'
                # The macOS system Python uses LibreSSL 2.8, which cannot
                # decode an Ed25519 CA key. P-256 matches the original Go
                # fixture CA and keeps strict verification enabled everywhere.
                run(['openssl', 'ecparam', '-name', 'prime256v1', '-genkey', '-noout', '-out', str(issuer)])
                run(['openssl', 'req', '-new', '-x509', '-key', str(issuer), '-sha256', '-days', '1', '-subj', '/CN=TEST ONLY M404 ' + name + ' local TLS CA', '-addext', 'basicConstraints=critical,CA:TRUE', '-addext', 'keyUsage=critical,keyCertSign,cRLSign', '-addext', 'subjectKeyIdentifier=hash', '-out', str(ca)])
                issuer.chmod(0o600)
                run(['openssl', 'req', '-new', '-key', str(key), '-subj', '/CN=TEST ONLY M404 local fixture', '-out', str(request)])
                names = 'DNS:localhost,IP:127.0.0.1'
                if name == 'master-tls':
                    names += ',DNS:admin.cdn.test,DNS:user.cdn.test,DNS:foreign.cdn.test'
                extensions.write_text('basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature\nextendedKeyUsage=serverAuth\nsubjectKeyIdentifier=hash\nauthorityKeyIdentifier=keyid,issuer\nsubjectAltName=' + names + '\n')
                run(['openssl', 'x509', '-req', '-in', str(request), '-CA', str(ca), '-CAkey', str(issuer), '-set_serial', '404', '-days', '1', '-extfile', str(extensions), '-out', str(leaf)])
                for source, target in ((ca, directory / 'test-only-ca.pem'), (leaf, directory / 'test-only-cert.pem')):
                    source.chmod(0o600)
                    source.replace(target)
            after = run(['openssl', 'pkey', '-in', str(key), '-pubout', '-outform', 'DER'])
            if after != leaf_public[name]:
                raise RuntimeError('M4-04 leaf SPKI changed unexpectedly')
        browser_ca = UI / 'test-only-browser-ca.pem'
        browser_ca.write_bytes((UI / 'master-tls/test-only-ca.pem').read_bytes() + (UI / 'license-tls/test-only-ca.pem').read_bytes())
        browser_ca.chmod(0o600)
        if any(path.read_bytes() != value for path, value in identities.items()):
            raise RuntimeError('M4-04 signing or secret-store identity changed unexpectedly')
        print('renewed only TEST ONLY TLS; leaf keys/SPKI, signing identities and databases preserved')
    finally:
        lock.rmdir()


def serve(native_only=False):
    ownership()
    LOGS.mkdir(parents=True, exist_ok=True)
    children, logs = [], []

    def stop(_signal, _frame):
        raise KeyboardInterrupt

    signal.signal(signal.SIGINT, stop)
    signal.signal(signal.SIGTERM, stop)
    stub = native_server()
    try:
        if not native_only:
            for name in ('license api', 'master HTTPS api', 'master task'):
                log = (LOGS / ('ui-' + name.replace(' ', '-') + '.log')).open('a')
                logs.append(log)
                children.append(subprocess.Popen([sys.executable, str(ROOT / 'scripts/e2e/reuse.py'), str(UI), name], cwd=ROOT, stdout=log, stderr=subprocess.STDOUT, start_new_session=True))
            context = ssl.create_default_context(cafile=str(UI / 'test-only-browser-ca.pem'))
            deadline = time.monotonic() + 45
            while True:
                if any(p.poll() is not None for p in children):
                    raise RuntimeError('M4-04 service exited; inspect owned service logs')
                try:
                    with urllib.request.urlopen('https://localhost:7822/api/admin/v1/captcha', context=context, timeout=3) as response:
                        if response.status == 200:
                            break
                except OSError:
                    pass
                if time.monotonic() >= deadline:
                    raise RuntimeError('M4-04 service startup timed out')
                time.sleep(.25)
        print('READY: ' + ('M4-04 native fixture only' if native_only else 'https://localhost:7822/admin/'), flush=True)
        while not children or all(p.poll() is None for p in children):
            time.sleep(1)
        raise RuntimeError('M4-04 service stopped unexpectedly')
    except KeyboardInterrupt:
        pass
    finally:
        signal.signal(signal.SIGINT, signal.SIG_IGN)
        signal.signal(signal.SIGTERM, signal.SIG_IGN)
        for child in children:
            if child.poll() is None:
                child.terminate()
        for child in children:
            try:
                child.wait(timeout=20)
            except subprocess.TimeoutExpired:
                child.kill()
                child.wait()
        for log in logs:
            log.close()
        stub.shutdown()
        stub.server_close()
        print('M4-04 processes stopped; owned data retained', flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('operation', choices=['prepare', 'serve', 'stop', 'native-only', 'start-stores', 'stop-stores', 'refresh-endpoints', 'renew-trust'])
    parser.add_argument('--source-root', type=Path, default=Path(os.environ.get('CDN_M404_SOURCE_ROOT', str(ROOT))))
    parser.add_argument('--binary-dir', type=Path, default=UI / 'run')
    args = parser.parse_args()
    if args.operation == 'prepare':
        prepare(args)
    elif args.operation in ('serve', 'native-only'):
        serve(args.operation == 'native-only')
    elif args.operation == 'refresh-endpoints':
        refresh_endpoints()
    elif args.operation == 'renew-trust':
        renew_trust()
    elif args.operation == 'stop':
        stop_runtime()
    else:
        stores(args.operation == 'start-stores')


if __name__ == '__main__':
    try:
        main()
    except (RuntimeError, OSError, ValueError, subprocess.SubprocessError) as error:
        print('M4-04 fixture: ' + str(error), file=sys.stderr)
        raise SystemExit(1)
