#!/usr/bin/env python3
"""Own fresh M4-05 PG/Redis/ES stores and a loopback DNS protocol fixture.

No historical database is copied, migrated, reset or replayed. The ordinary
API, reliable task process and native provider adapter use this isolated data.
The protocol fixture is local evidence, not live DNS-provider acceptance.
"""
import argparse
import ipaddress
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
from socketserver import BaseRequestHandler, ThreadingTCPServer
from threading import Lock, Thread
import time
import urllib.request
from urllib.parse import parse_qs, urlsplit

from m402_dns_runtime import private_json, run

ROOT = Path(__file__).resolve().parents[2]
FINAL = ROOT / 'frontend/admin/vue-vben/.cache/review/M4-05-final'
UI = FINAL / 'ui'
LOGS = ROOT / 'dist/validation/M4-05'
PG_IMAGE = 'postgres:17.11-alpine@sha256:b0f9560a2de083e2cc7382e75f808c7381a32852a7ec49117deedb300e552b24'
REDIS_IMAGE = 'redis:7.2.16-alpine@sha256:29e8589c3f9ba699b5f7aa4b3c7733c58852a3626439e619aa0ee78de08c6ca0'
PROBE = FINAL / 'probe'


def run_es(operation):
    """Retain the helper's safe diagnostics without printing private environments."""
    LOGS.mkdir(parents=True, exist_ok=True)
    path = LOGS / ('es-' + operation + '.log')
    with path.open('a') as log:
        log.write('M405 owned ES operation: ' + operation + '\n')
        log.flush()
        result = subprocess.run([sys.executable, str(ROOT / 'scripts/tests/m405_monitor_es.py'), operation],
                                stdout=log, stderr=subprocess.STDOUT, check=False)
    if result.returncode:
        raise RuntimeError('M405 owned ES ' + operation + ' failed; inspect ' + path.name)


def prepare_probe(address):
    """Use one explicitly selected existing RFC1918 interface, never an alias."""
    selected = ipaddress.ip_address(address)
    if selected.version != 4 or not any(selected in ipaddress.ip_network(net) for net in ('10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16')):
        raise RuntimeError('M4-05 requires an explicit existing RFC1918 probe address')
    import socket
    for port in (7841, 7842, 7843):
        with socket.socket() as probe:
            probe.bind((address, port))
    PROBE.mkdir(mode=0o700)
    ca, key, certificate = PROBE / 'test-only-ca.pem', PROBE / 'test-only-key.pem', PROBE / 'test-only-cert.pem'
    issuer, request, extensions = PROBE / 'test-only-ca-key.pem', PROBE / '.request.pem', PROBE / '.extensions.cnf'
    try:
        run(['openssl', 'ecparam', '-name', 'prime256v1', '-genkey', '-noout', '-out', str(issuer)])
        run(['openssl', 'req', '-new', '-x509', '-key', str(issuer), '-sha256', '-days', '365', '-subj', '/CN=TEST ONLY M405 probe CA', '-addext', 'basicConstraints=critical,CA:TRUE', '-addext', 'keyUsage=critical,keyCertSign,cRLSign', '-addext', 'subjectKeyIdentifier=hash', '-out', str(ca)])
        run(['openssl', 'ecparam', '-name', 'prime256v1', '-genkey', '-noout', '-out', str(key)])
        run(['openssl', 'req', '-new', '-key', str(key), '-subj', '/CN=TEST ONLY M405 probe', '-out', str(request)])
        extensions.write_text('basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature\nextendedKeyUsage=serverAuth\nsubjectKeyIdentifier=hash\nauthorityKeyIdentifier=keyid,issuer\nsubjectAltName=DNS:m405-probe.test,IP:' + address + '\n')
        run(['openssl', 'x509', '-req', '-in', str(request), '-CA', str(ca), '-CAkey', str(issuer), '-set_serial', '405', '-days', '7', '-extfile', str(extensions), '-out', str(certificate)])
        for path in (ca, issuer, key, certificate):
            path.chmod(0o600)
    finally:
        for path in (request, extensions):
            path.unlink(missing_ok=True)
    state = {'task': 'M4-05', 'runId': ownership()['runId'], 'address': address,
             'host': 'm405-probe.test', 'path': '/m405-health',
             'httpPort': 7841, 'httpsPort': 7842, 'tcpPort': 7843,
             'httpStatus': 200, 'httpsStatus': 200, 'tcpOpen': True,
             'httpRequests': 0, 'httpsRequests': 0, 'tcpConnections': 0, 'rejectedRequests': 0}
    private_json(PROBE / 'state.json', state)
    private_json(UI / 'probe-config.json', {'runId': state['runId'], 'probeAddress': address,
        'probe_ca_file': str(ca), 'host': state['host'], 'path': state['path'],
        'httpPort': 7841, 'httpsPort': 7842, 'tcpPort': 7843})


def require_completed_probes():
    completed = json.loads((UI / 'live-monitor-state.json').read_text())
    if (set(completed.get('protocolsDone', [])) != {'HTTP', 'HTTPS', 'TCP', 'PING'}
            or completed.get('processesRegistered') is not True
            or completed.get('restartVerified') is not True
            or completed.get('routeStage') != 'RECOVERED'
            or completed.get('bandwidthStage') != 'RECOVERED'
            or completed.get('bandwidthDuplicateVerified') is not True):
        raise RuntimeError('M405 physical probes, restart and historical target-state checkpoints required before snapshot-only reuse')


def require_reference_environment(receipt):
    reference = UI / 'references.json'
    binding = json.loads(reference.read_text())
    reuse = json.loads((UI / 'reuse.json').read_text())
    if binding.get('runId') != receipt['runId'] or reuse.get('runId') != receipt['runId']:
        raise RuntimeError('M405 retained reference identity changed')
    for name in ('master HTTPS api', 'master task', 'master migrate'):
        if reuse['services'][name]['environment'].get('CDN_M405_REFERENCE_FILE') != str(reference):
            raise RuntimeError('M405 retained reference adapter environment missing')


class ProbeRuntime:
    """Actual HTTP/TLS/TCP listeners; only the loopback guarded controller changes results."""

    def __init__(self, *, snapshot_only=False):
        self.lock = Lock()
        self.http = []
        self.tcp = None
        self.receipt = ownership()
        self.snapshot_only = snapshot_only
        state = self.snapshot()
        if snapshot_only:
            return
        address = state['address']
        runtime = self

        class HTTPHandler(BaseHTTPRequestHandler):
            def log_message(self, *_):
                pass

            def respond(self):
                with runtime.lock:
                    value = runtime.read()
                    host = self.headers.get('Host', '').split(':')[0]
                    if host != value['host'] or urlsplit(self.path).path != value['path']:
                        value['rejectedRequests'] += 1
                        status = 404
                    else:
                        prefix = 'https' if isinstance(self.connection, ssl.SSLSocket) else 'http'
                        value[prefix + 'Requests'] += 1
                        status = value[prefix + 'Status']
                    private_json(PROBE / 'state.json', value)
                body = b'TEST ONLY M405 probe\n'
                self.send_response(status)
                self.send_header('Content-Type', 'text/plain')
                self.send_header('Content-Length', str(len(body)))
                self.end_headers()
                if self.command != 'HEAD':
                    try:
                        self.wfile.write(body)
                    except (BrokenPipeError, ConnectionResetError):
                        pass  # A timed-out probe may close its connection before this test response.

            do_GET = do_HEAD = respond

        try:
            for port, tls in ((state['httpPort'], False), (state['httpsPort'], True)):
                server = ThreadingHTTPServer((address, port), HTTPHandler)
                server.daemon_threads = True
                if tls:
                    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
                    context.minimum_version = ssl.TLSVersion.TLSv1_2
                    context.load_cert_chain(PROBE / 'test-only-cert.pem', PROBE / 'test-only-key.pem')
                    server.socket = context.wrap_socket(server.socket, server_side=True)
                Thread(target=server.serve_forever, daemon=True).start()
                self.http.append(server)
            self.set_tcp(state['tcpOpen'])
        except BaseException:
            self.close()
            raise

    def read(self):
        value = json.loads((PROBE / 'state.json').read_text())
        if value.get('runId') != self.receipt['runId'] or value.get('task') != 'M4-05':
            raise RuntimeError('M405 probe ownership changed')
        return value

    def snapshot(self):
        with self.lock:
            return self.read()

    def set_tcp(self, enabled):
        if not enabled and self.tcp:
            self.tcp.shutdown()
            self.tcp.server_close()
            self.tcp = None
        if enabled and not self.tcp:
            runtime = self

            class TCPHandler(BaseRequestHandler):
                def handle(self):
                    with runtime.lock:
                        value = runtime.read()
                        value['tcpConnections'] += 1
                        private_json(PROBE / 'state.json', value)

            class TCPServer(ThreadingTCPServer):
                allow_reuse_address = True
                daemon_threads = True

            state = self.snapshot()
            self.tcp = TCPServer((state['address'], state['tcpPort']), TCPHandler)
            Thread(target=self.tcp.serve_forever, daemon=True).start()

    def change(self, value):
        if self.snapshot_only:
            raise RuntimeError('M405 completed probe history is read-only')
        if set(value) - {'httpStatus', 'httpsStatus', 'tcpOpen'}:
            raise RuntimeError('M405 unknown probe control field')
        for field in ('httpStatus', 'httpsStatus'):
            if field in value and (type(value[field]) is not int or not 200 <= value[field] <= 599):
                raise RuntimeError('M405 invalid probe response status')
        if 'tcpOpen' in value and type(value['tcpOpen']) is not bool:
            raise RuntimeError('M405 invalid TCP control value')
        if 'tcpOpen' in value:
            self.set_tcp(value['tcpOpen'])
        with self.lock:
            state = self.read()
            state.update(value)
            private_json(PROBE / 'state.json', state)
        return self.snapshot()

    def close(self):
        self.set_tcp(False)
        for server in self.http:
            server.shutdown()
            server.server_close()
        self.http.clear()


def ownership():
    state = json.loads((FINAL / 'ownership.json').read_text())
    if state.get('task') != 'M4-05' or not re.fullmatch(r'[a-f0-9]{24}', state.get('runId', '')):
        raise RuntimeError('invalid M4-05 ownership receipt')
    if not (FINAL / 'PENDING').is_file() and not (FINAL / 'UI_SUCCESS').is_file():
        raise RuntimeError('M4-05 group marker required')
    for name in state['containers']:
        label = run(['docker', 'inspect', '--format', '{{index .Config.Labels "cdn-go.e2e.run"}}', name], text=True).strip()
        task = run(['docker', 'inspect', '--format', '{{index .Config.Labels "cdn-go.e2e.task"}}', name], text=True).strip()
        if label != state['runId'] or task != 'M4-05' or not name.startswith('cdn-go-e2e-' + state['runId'] + '-'):
            raise RuntimeError('M4-05 container ownership mismatch')
    for name in state['volumes']:
        expected = 'cdn-go-e2e-' + state['runId']
        if name not in (expected + '-postgres-data', expected + '-redis-data'):
            raise RuntimeError('M4-05 volume scope mismatch')
        label = run(['docker', 'volume', 'inspect', '--format', '{{index .Labels "cdn-go.e2e.run"}}|{{index .Labels "cdn-go.e2e.task"}}', name], text=True).strip()
        if label != state['runId'] + '|M4-05':
            raise RuntimeError('M4-05 volume ownership mismatch')
    return state


def address(name, port):
    value = run(['docker', 'port', name, str(port) + '/tcp'], text=True).strip()
    if not re.fullmatch(r'127\.0\.0\.1:[1-9][0-9]{0,4}', value):
        raise RuntimeError('M4-05 stores must remain loopback-only')
    return value


def wait_pg(name):
    deadline = time.monotonic() + 30
    while subprocess.run(['docker', 'exec', name, 'pg_isready', '-U', 'e2e'], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode:
        if time.monotonic() >= deadline:
            raise RuntimeError('M4-05 PostgreSQL startup failed')
        time.sleep(.25)


def prepare(args):
    if FINAL.exists():
        raise RuntimeError('M4-05 candidate exists; resume it without prepare or reseeding')
    if not args.probe_address:
        raise RuntimeError('CDN_M405_PROBE_ADDRESS must name the explicitly approved existing interface')
    selected = ipaddress.ip_address(args.probe_address)
    if selected.version != 4 or not any(selected in ipaddress.ip_network(net) for net in ('10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16')):
        raise RuntimeError('M405 probe must use the approved existing RFC1918 interface')
    for port in (7832, 7833, 7834, 7835, 7836):
        import socket
        with socket.socket() as probe:
            probe.bind(('127.0.0.1', port))
    for port in (7841, 7842, 7843):
        with socket.socket() as probe:
            probe.bind((args.probe_address, port))
    FINAL.mkdir(mode=0o700, parents=True)
    UI.mkdir(mode=0o700)
    LOGS.mkdir(parents=True, exist_ok=True)
    run_id = secrets.token_hex(12)
    state = {'task': 'M4-05', 'runId': run_id, 'containers': [], 'volumes': []}
    private_json(FINAL / 'ownership.json', state)
    (FINAL / 'PENDING').write_text('M4-05 local validation in progress; no live DNS or VM evidence\n')
    for kind, port, image, options in (
        ('postgres', 5432, PG_IMAGE, ['-e', 'POSTGRES_USER=e2e', '-e', 'POSTGRES_PASSWORD=FAKE_M405_POSTGRES', '-e', 'POSTGRES_DB=cdn_go_e2e']),
        ('redis', 6379, REDIS_IMAGE, []),
    ):
        name = 'cdn-go-e2e-' + run_id + '-' + kind
        volume = name + '-data'
        run(['docker', 'volume', 'create', '--label', 'cdn-go.e2e.run=' + run_id, '--label', 'cdn-go.e2e.task=M4-05', volume])
        state['volumes'].append(volume)
        private_json(FINAL / 'ownership.json', state)
        command = ['docker', 'run', '-d', '--name', name, '--label', 'cdn-go.e2e.run=' + run_id, '--label', 'cdn-go.e2e.task=M4-05', '-p', '127.0.0.1::' + str(port), '--mount', 'type=volume,source=' + volume + ',target=' + ('/var/lib/postgresql/data' if kind == 'postgres' else '/data'), *options, image]
        if kind == 'redis':
            command += ['redis-server', '--appendonly', 'yes']
        run(command)
        state['containers'].append(name)
        private_json(FINAL / 'ownership.json', state)
    pg = next(n for n in state['containers'] if n.endswith('-postgres'))
    redis = next(n for n in state['containers'] if n.endswith('-redis'))
    wait_pg(pg)
    pg_address, redis_address = address(pg, 5432), address(redis, 6379)
    for database in ('cdn_go_m405_ui', 'cdn_go_m405_license', 'cdn_go_m405_tests'):
        run(['docker', 'exec', pg, 'createdb', '-U', 'e2e', database])
    run_es('prepare')
    base = {'runId': run_id, 'postgresContainer': pg, 'redisContainer': redis, 'redisAddress': redis_address, 'esConfigFile': str(FINAL / 'es/private.json')}
    dsn = 'postgres://e2e:FAKE_M405_POSTGRES@' + pg_address + '/'
    for file, database in (('dependencies.json', 'cdn_go_m405_tests'), ('ui-dependencies.json', 'cdn_go_m405_ui')):
        private_json(FINAL / file, {**base, 'database': database, 'dsn': dsn + database + '?sslmode=disable', 'licenseDSN': dsn + 'cdn_go_m405_license?sslmode=disable'})
    private_json(FINAL / 'native-dns.json', {
        'task': 'M4-05', 'runId': run_id,
        'zones': {'FAKE_M405_ZONE': 'example.test', 'FAKE_M405_EMPTY_ZONE': 'empty.example.test'},
        'records': {}, 'creates': 0, 'updates': 0, 'deletes': 0,
        'reads': 0, 'writeAttempts': 0, 'failures': [],
    })
    prepare_probe(args.probe_address)
    env = {k: v for k, v in os.environ.items() if not k.startswith(('CDN_', 'GOWIND_', 'AUDIT_'))}
    env.update(CDN_M405_UI_DIR=str(UI), CDN_M405_BINARY_DIR=str(args.binary_dir.resolve()), CDN_M405_SOURCE_ROOT=str(args.source_root.resolve()), CDN_M405_DEPENDENCIES=str(FINAL / 'ui-dependencies.json'))
    with (LOGS / 'ui-prepare.log').open('w') as log:
        result = subprocess.run(['go', 'test', '-tags=integration,m405_review', '-count=1', '-run', '^TestM405PrepareBrowserFixture$', './tools/e2e'], cwd=args.source_root / 'backend', env=env, stdout=log, stderr=subprocess.STDOUT)
    if result.returncode:
        raise RuntimeError('M4-05 fresh initialization failed; inspect ui-prepare.log')
    print('prepared fresh M4-05 PG/Redis/ES, TEST ONLY identity/license and native-protocol state; PENDING until final UI evidence')


def native_server(probes):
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
            if query.path == '/__m405_control':
                if self.command != 'POST':
                    self.respond(405, {'error': 'test control requires POST'})
                    return
                value = self.payload()
                if value.get('runId') != receipt['runId']:
                    self.respond(403, {'error': 'test fixture ownership mismatch'})
                    return
                if value.get('operation') == 'probe-state':
                    try:
                        state = probes.change(value.get('value', {}))
                    except RuntimeError:
                        self.respond(400, {'error': 'invalid owned probe control'})
                        return
                    self.respond(200, state)
                    return
                if value.get('operation') == 'probe-snapshot':
                    self.respond(200, probes.snapshot())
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
                        if not record['id'].startswith('FAKE_M405_') or record['zone_id'] not in state['zones']:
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
            if not self.headers.get('Authorization', '').startswith('Bearer FAKE_M405_'):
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
                        native_id = 'FAKE_M405_CREATED_' + str(state['creates'])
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

    server = ThreadingHTTPServer(('127.0.0.1', 7836), Handler)
    Thread(target=server.serve_forever, daemon=True).start()
    return server


def stores(start):
    state = ownership()
    for name in state['containers']:
        run(['docker', 'start' if start else 'stop', name])
    run_es('start' if start else 'stop')
    if start:
        wait_pg(next(n for n in state['containers'] if n.endswith('-postgres')))
        refresh_endpoints()
    print('M4-05 stores ' + ('started' if start else 'stopped; final owned volumes retained'))


def stop_runtime(without_probes=False):
    state = ownership()
    body = json.dumps({'operation': 'stop-runtime', 'runId': state['runId']}).encode()
    request = urllib.request.Request('http://127.0.0.1:7836/__m405_control', data=body, headers={'Content-Type': 'application/json'})
    with urllib.request.urlopen(request, timeout=3) as response:
        if response.status != 200 or json.load(response) != {'stopping': True}:
            raise RuntimeError('M4-05 owned runtime did not accept shutdown')
    import socket
    deadline = time.monotonic() + 30
    while True:
        listening = False
        endpoints = [('127.0.0.1', (7832, 7833, 7834, 7835, 7836))]
        if not without_probes:
            probe_state = json.loads((PROBE / 'state.json').read_text())
            endpoints.append((probe_state['address'], (7841, 7842, 7843)))
        for host, ports in endpoints:
            for port in ports:
                with socket.socket() as probe:
                    probe.settimeout(.25)
                    listening = listening or probe.connect_ex((host, port)) == 0
        if not listening:
            break
        if time.monotonic() >= deadline:
            raise RuntimeError('M4-05 runtime shutdown timed out; owned listeners remain')
        time.sleep(.25)
    print('M4-05 owned runtime shut down; API/license/native listeners closed')


def refresh_endpoints():
    state = ownership()
    pg = next(n for n in state['containers'] if n.endswith('-postgres'))
    redis = next(n for n in state['containers'] if n.endswith('-redis'))
    pg_address, redis_address = address(pg, 5432), address(redis, 6379)
    for filename, database in (('dependencies.json', 'cdn_go_m405_tests'), ('ui-dependencies.json', 'cdn_go_m405_ui')):
        path = FINAL / filename
        value = json.loads(path.read_text())
        for field, expected in (('dsn', database), ('licenseDSN', 'cdn_go_m405_license')):
            original = urlsplit(value[field])
            if original.hostname != '127.0.0.1' or original.path != '/' + expected:
                raise RuntimeError('M4-05 database scope mismatch')
            value[field] = original._replace(netloc=original.netloc.rsplit('@', 1)[0] + '@' + pg_address).geturl()
        value['redisAddress'] = redis_address
        private_json(path, value)
    secret_dsn = FINAL / 'secret-postgres-dsn.txt'
    if secret_dsn.exists():
        original = urlsplit(secret_dsn.read_text().strip())
        if original.scheme != 'postgres' or original.hostname != '127.0.0.1' or original.path != '/cdn_go_m405_secret':
            raise RuntimeError('M4-05 secret database scope mismatch')
        secret_dsn.write_text(original._replace(netloc=original.netloc.rsplit('@', 1)[0] + '@' + pg_address).geturl() + '\n')
        secret_dsn.chmod(0o600)
    reuse_file = UI / 'reuse.json'
    if reuse_file.exists():
        reuse = json.loads(reuse_file.read_text())
        es = json.loads((FINAL / 'es/private.json').read_text())
        if (reuse.get('runId') != state['runId'] or set(reuse['containers']) != set(state['containers'])
                or es.get('runId') != state['runId'] or es.get('container') != 'cdn-go-e2e-' + state['runId'] + '-es'
                or not re.fullmatch(r'https://127\.0\.0\.1:[1-9][0-9]{0,4}', es['url'])):
            raise RuntimeError('M4-05 retained service ownership mismatch')
        for service in reuse['services'].values():
            environment = service['environment']
            if 'CDN_MASTER_ES_URL' in environment:
                if not re.fullmatch(r'https://127\.0\.0\.1:[1-9][0-9]{0,4}', environment['CDN_MASTER_ES_URL']):
                    raise RuntimeError('M4-05 retained service ES scope mismatch')
                environment['CDN_MASTER_ES_URL'] = es['url']
        private_json(reuse_file, reuse)


def renew_trust(without_probes=False):
    """Renew only TEST ONLY leaves with retained CAs; keep monitor pin and identities."""
    ownership()
    import socket
    endpoints = [('127.0.0.1', (7832, 7833, 7834, 7835, 7836))]
    if without_probes:
        require_completed_probes()
    else:
        probe_state = json.loads((PROBE / 'state.json').read_text())
        endpoints.append((probe_state['address'], (7841, 7842, 7843)))
    for address, ports in endpoints:
        for port in ports:
            with socket.socket() as check:
                check.settimeout(.25)
                if check.connect_ex((address, port)) == 0:
                    raise RuntimeError('stop owned M405 services/daemons before renewing TEST ONLY leaves')
    run_es('renew-trust')
    directories = [UI / 'master-tls', UI / 'license-tls', PROBE]
    for directory in directories:
        for name in ('test-only-ca.pem', 'test-only-ca-key.pem', 'test-only-key.pem', 'test-only-cert.pem'):
            file = directory / name
            if not file.is_file() or file.is_symlink():
                raise RuntimeError('M405 retained CA/leaf identity required before any renewal')
    identities = {}
    for pattern in ('*test-only*keys.json', '*test-only*signing.pem', '*test-only*.key'):
        for file in UI.glob(pattern):
            identities[file] = file.read_bytes()
    lock = UI / '.m405-renew-trust.lock'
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
                raise RuntimeError('M405 certificate SAN scope changed unexpectedly')
            with tempfile.TemporaryDirectory(prefix='.m405-tls-', dir=UI) as temporary:
                temporary = Path(temporary)
                request, leaf, extensions = temporary / 'request.pem', temporary / 'cert.pem', temporary / 'extensions.cnf'
                run(['openssl', 'req', '-new', '-key', str(key), '-subj', '/CN=TEST ONLY M405 local fixture', '-out', str(request)])
                extensions.write_text('basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature\nextendedKeyUsage=serverAuth\nsubjectKeyIdentifier=hash\nauthorityKeyIdentifier=keyid,issuer\nsubjectAltName=' + sans + '\n')
                run(['openssl', 'x509', '-req', '-in', str(request), '-CA', str(ca), '-CAkey', str(issuer), '-set_serial', str(time.time_ns()), '-days', '7', '-extfile', str(extensions), '-out', str(leaf)])
                run(['openssl', 'verify', '-CAfile', str(ca), str(leaf)])
                leaf.chmod(0o600)
                leaf.replace(directory / 'test-only-cert.pem')
            if ca.read_bytes() != ca_before or issuer.read_bytes() != issuer_before or key.read_bytes() != key_before or run(['openssl', 'pkey', '-in', str(key), '-pubout', '-outform', 'DER']) != spki_before:
                raise RuntimeError('M405 CA/pin or leaf identity changed unexpectedly')
        browser_ca = UI / 'test-only-browser-ca.pem'
        expected = (UI / 'master-tls/test-only-ca.pem').read_bytes() + (UI / 'license-tls/test-only-ca.pem').read_bytes()
        if browser_ca.read_bytes() != expected:
            raise RuntimeError('M405 existing browser CA bundle differs from retained issuers')
        if any(path.read_bytes() != value for path, value in identities.items()):
            raise RuntimeError('M405 signing or secret-store identity changed unexpectedly')
        print('M405 TEST ONLY leaves renewed; original CA bytes/pins, leaf keys/SPKI and all data identities retained')
    finally:
        lock.rmdir()


def serve(native_only=False, without_task=False, without_probes=False):
    receipt = ownership()
    if not native_only:
        require_reference_environment(receipt)
    if without_probes:
        require_completed_probes()
    LOGS.mkdir(parents=True, exist_ok=True)
    children, logs = [], []

    def stop(_signal, _frame):
        raise KeyboardInterrupt

    signal.signal(signal.SIGINT, stop)
    signal.signal(signal.SIGTERM, stop)
    probes = ProbeRuntime(snapshot_only=without_probes)
    stub = None
    try:
        stub = native_server(probes)
        if not native_only:
            names = ('license api', 'master HTTPS api') if without_task else ('license api', 'master HTTPS api', 'master task')
            for name in names:
                log = (LOGS / ('ui-' + name.replace(' ', '-') + '.log')).open('a')
                logs.append(log)
                children.append(subprocess.Popen([sys.executable, str(ROOT / 'scripts/e2e/reuse.py'), str(UI), name], cwd=ROOT, stdout=log, stderr=subprocess.STDOUT, start_new_session=True))
            context = ssl.create_default_context(cafile=str(UI / 'test-only-browser-ca.pem'))
            deadline = time.monotonic() + 45
            while True:
                if any(p.poll() is not None for p in children):
                    raise RuntimeError('M4-05 service exited; inspect owned service logs')
                try:
                    with urllib.request.urlopen('https://localhost:7832/api/admin/v1/captcha', context=context, timeout=3) as response:
                        if response.status == 200:
                            break
                except OSError:
                    pass
                if time.monotonic() >= deadline:
                    raise RuntimeError('M4-05 service startup timed out')
                time.sleep(.25)
        print('READY: ' + ('M4-05 native fixture only' if native_only else 'https://localhost:7832/admin/'), flush=True)
        while not children or all(p.poll() is None for p in children):
            time.sleep(1)
        raise RuntimeError('M4-05 service stopped unexpectedly')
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
        if stub:
            stub.shutdown()
            stub.server_close()
        probes.close()
        print('M4-05 processes stopped; owned data retained', flush=True)


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('operation', choices=['prepare', 'serve', 'stop', 'native-only', 'start-stores', 'stop-stores', 'refresh-endpoints', 'renew-trust'])
    parser.add_argument('--source-root', type=Path, default=Path(os.environ.get('CDN_M405_SOURCE_ROOT', str(ROOT))))
    parser.add_argument('--binary-dir', type=Path, default=UI / 'run')
    parser.add_argument('--probe-address', default=os.environ.get('CDN_M405_PROBE_ADDRESS', ''))
    parser.add_argument('--without-task', action='store_true', help='read-only review without the background scheduler; does not bypass business guards')
    parser.add_argument('--without-probes', action='store_true', help='only after original physical probes/restart and target-state checkpoints: preserve snapshots without binding the old host address')
    args = parser.parse_args()
    if args.operation == 'prepare':
        prepare(args)
    elif args.operation in ('serve', 'native-only'):
        serve(args.operation == 'native-only', args.without_task, args.without_probes)
    elif args.operation == 'refresh-endpoints':
        refresh_endpoints()
    elif args.operation == 'renew-trust':
        renew_trust(args.without_probes)
    elif args.operation == 'stop':
        stop_runtime(args.without_probes)
    else:
        stores(args.operation == 'start-stores')


if __name__ == '__main__':
    try:
        main()
    except (RuntimeError, OSError, ValueError, subprocess.SubprocessError) as error:
        print('M4-05 fixture: ' + str(error), file=sys.stderr)
        raise SystemExit(1)
