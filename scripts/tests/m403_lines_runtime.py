#!/usr/bin/env python3
"""Own isolated M4-03 stores; copy only passed M4-02 UI inputs read-only.

No task daemon, native DNS service, node connection or historical DB migration.
The page exercises unbound configuration; directed PG tests exercise DNS workers.
"""
import copy
import json
import os
from pathlib import Path
import secrets
import shutil
import signal
import ssl
import subprocess
import sys
import time
import urllib.request
from urllib.parse import urlsplit, urlunsplit

from m402_dns_runtime import database_source, private_json, refresh_trust, run

ROOT = Path(__file__).resolve().parents[2]
REVIEW = ROOT / 'frontend/admin/vue-vben/.cache/review'
SOURCE = REVIEW / 'M4-02-final/ui'
FINAL = REVIEW / 'M4-03-final'
UI = FINAL / 'ui'
LOGS = ROOT / 'dist/validation/M4-03'


def owned(state):
    for name in state['containers']:
        label = run(['docker', 'inspect', '--format', '{{index .Config.Labels "cdn-go.e2e.run"}}', name], text=True).strip()
        if label != state['runId'] or not name.startswith('cdn-go-e2e-' + state['runId'] + '-'):
            raise RuntimeError('fixture ownership mismatch')


def wait_pg(name):
    deadline = time.monotonic() + 30
    while subprocess.run(['docker', 'exec', name, 'pg_isready', '-U', 'e2e'], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode:
        if time.monotonic() >= deadline:
            raise RuntimeError('fixture PostgreSQL startup failed')
        time.sleep(.25)


def prepare():
    if FINAL.exists():
        raise RuntimeError('existing candidate must be reused, not overwritten')
    if not (SOURCE.parent / 'UI_SUCCESS').is_file():
        raise RuntimeError('passed source UI receipt required')
    state = json.loads((SOURCE / 'reuse.json').read_text())
    owned(state)
    source_pg = next(n for n in state['containers'] if n.endswith('-postgres'))
    redis_image = run(['docker', 'inspect', '--format', '{{.Config.Image}}', next(n for n in state['containers'] if n.endswith('-redis'))], text=True).strip()
    started = run(['docker', 'inspect', '--format', '{{.State.Running}}', source_pg], text=True).strip() != 'true'
    if started:
        run(['docker', 'start', source_pg])
    try:
        wait_pg(source_pg)
        FINAL.mkdir(mode=0o700)
        (FINAL / 'PENDING').write_text('M4-03 directed validation; not live DNS/VM evidence\n')
        shutil.copytree(SOURCE, UI, ignore=shutil.ignore_patterns('playwright-results', '*.log', 'reuse-configs'))
        for file in UI.rglob('*'):
            if file.is_file() and file.suffix in ('.json', '.yaml'):
                file.write_text(file.read_text().replace(str(SOURCE), str(UI)))
                file.chmod(0o600)
        state = json.loads((UI / 'reuse.json').read_text())
        state['services'] = {k: v for k, v in state['services'].items() if k in ('license api', 'master HTTPS api')}
        run_id = secrets.token_hex(12)
        pg, redis = 'cdn-go-e2e-' + run_id + '-postgres', 'cdn-go-e2e-' + run_id + '-redis'
        state['runId'], state['containers'] = run_id, [pg, redis]
        private_json(UI / 'reuse.json', state)
        run(['docker', 'run', '-d', '--name', pg, '--label', 'cdn-go.e2e.run=' + run_id, '-p', '127.0.0.1::5432', '-e', 'POSTGRES_USER=e2e', '-e', 'POSTGRES_PASSWORD=FAKE_M403_POSTGRES', '-e', 'POSTGRES_DB=cdn_go_e2e', 'postgres:17.11-alpine@sha256:b0f9560a2de083e2cc7382e75f808c7381a32852a7ec49117deedb300e552b24'])
        run(['docker', 'run', '-d', '--name', redis, '--label', 'cdn-go.e2e.run=' + run_id, '-p', '127.0.0.1::6379', redis_image])
        wait_pg(pg)
        pg_address = run(['docker', 'port', pg, '5432/tcp'], text=True).strip()
        targets = {'license api': 'cdn_go_m403_license', 'master HTTPS api': 'cdn_go_m403'}
        for name, target in targets.items():
            service = state['services'][name]
            config = Path(service['args'][service['args'].index('--conf') + 1]) / 'fixture.yaml'
            raw = config.read_text()
            source = database_source(raw)
            template = source.path.lstrip('/')
            if template not in ('cdn_go_m402', 'cdn_go_m402_license'):
                raise RuntimeError('unexpected source database')
            run(['docker', 'exec', pg, 'createdb', '-U', 'e2e', target])
            dump = run(['docker', 'exec', source_pg, 'pg_dump', '-U', 'e2e', '--no-owner', '--no-privileges', template])
            run(['docker', 'exec', '-i', pg, 'psql', '-U', 'e2e', '-d', target, '-v', 'ON_ERROR_STOP=1'], input=dump)
            dsn = urlunsplit(source._replace(netloc='e2e:FAKE_M403_POSTGRES@' + pg_address, path='/' + target))
            raw = raw.replace(json.dumps(source.geturl()), json.dumps(dsn))
            for old, new in ((':7790', ':7815'), (':7804', ':7812'), (':7805', ':7813'), (':7806', ':7814')):
                raw = raw.replace(old, new)
            config.write_text(raw)
            config.chmod(0o600)
            service['environment'] = {k: v for k, v in service['environment'].items() if not k.startswith(('CDN_M402_', 'CDN_MASTER_ES_'))}
            if name == 'master HTTPS api':
                service['environment']['CDN_MASTER_COMMUNICATION_PUBLIC_URL'] = 'https://127.0.0.1:7814'
        state['services']['master migrate'] = copy.deepcopy(state['services']['master HTTPS api'])
        state['services']['master migrate']['args'][0] = 'migrate'
        run(['docker', 'exec', pg, 'createdb', '-U', 'e2e', 'cdn_go_m403_tests'])
        state['databases'] = list(targets.values()) + ['cdn_go_m403_tests']
        private_json(UI / 'reuse.json', state)
        private_json(FINAL / 'dependencies.json', {'dsn': 'postgres://e2e:FAKE_M403_POSTGRES@' + pg_address + '/cdn_go_m403_tests?sslmode=disable', 'database': 'cdn_go_m403_tests'})
        private_json(FINAL / 'ui-dependencies.json', {'dsn': dsn, 'keyFile': state['services']['master HTTPS api']['environment']['CDN_MASTER_KEYS_FILE']})
        for name in ('master-tls', 'license-tls'):
            refresh_trust(UI / name)
        (UI / 'test-only-browser-ca.pem').write_bytes((UI / 'master-tls/test-only-ca.pem').read_bytes() + (UI / 'license-tls/test-only-ca.pem').read_bytes())
        (UI / 'test-only-browser-ca.pem').chmod(0o600)
        raw = (UI / 'runtime.json').read_text()
        for old, new in ((':7790', ':7815'), (':7804', ':7812'), (':7805', ':7813'), (':7806', ':7814')):
            raw = raw.replace(old, new)
        runtime = json.loads(raw)
        runtime.update(postgresContainer=pg, redisContainer=redis, masterTLSURL='https://localhost:7812/', masterCommunicationURL='https://127.0.0.1:7814', masterHTTPURL='http://localhost:7813', masterCAFile=str(UI / 'test-only-browser-ca.pem'))
        private_json(UI / 'runtime.json', runtime)
    finally:
        if started:
            run(['docker', 'stop', source_pg])
    print('prepared M4-03 owned stores; source dump read-only, source store state restored')


def build():
    # Borrow only the public TEST ONLY verification key; no secret in build flags.
    import base64
    der = run(['openssl', 'pkey', '-in', str(UI / 'license-test-only-signing.pem'), '-pubout', '-outform', 'DER'])
    if len(der) != 44 or der[:12] != bytes.fromhex('302a300506032b6570032100'):
        raise RuntimeError('unexpected test signing key')
    key = base64.urlsafe_b64encode(der[-32:]).decode().rstrip('=')
    with (LOGS / 'browser-master-build.log').open('w') as log:
        command = ['go', 'build', '-tags=development', '-trimpath', '-ldflags=-X cdn-go/pkg/licenseclient.VerificationKey=' + key, '-o', str(UI / 'run/cdn-master'), './app/admin/service/cmd/server']
        if subprocess.run(command, cwd=ROOT / 'backend', stdout=log, stderr=subprocess.STDOUT, env={**os.environ, 'GOCACHE': str(LOGS / 'go-cache')}).returncode:
            raise RuntimeError('browser master build failed; inspect log')
    print('built current master; no provider override or task daemon')


def stores(start):
    state = json.loads((UI / 'reuse.json').read_text())
    owned(state)
    for name in state['containers']:
        run(['docker', 'start' if start else 'stop', name])
    if start:
        wait_pg(next(n for n in state['containers'] if n.endswith('-postgres')))
        refresh_endpoints()
    print('owned stores ' + ('started; private endpoints refreshed' if start else 'stopped; volumes retained'))


def refresh_endpoints():
    state = json.loads((UI / 'reuse.json').read_text())
    owned(state)
    pg = next(n for n in state['containers'] if n.endswith('-postgres'))
    address = run(['docker', 'port', pg, '5432/tcp'], text=True).strip()
    endpoint = urlsplit('postgres://' + address)
    if endpoint.hostname != '127.0.0.1' or not endpoint.port:
        raise RuntimeError('fixture database must remain loopback-only')
    for name in ('dependencies.json', 'ui-dependencies.json'):
        path = FINAL / name
        config = json.loads(path.read_text())
        source = urlsplit(config['dsn'])
        expected = '/cdn_go_m403_tests' if name == 'dependencies.json' else '/cdn_go_m403'
        if source.hostname != '127.0.0.1' or source.path != expected:
            raise RuntimeError('unexpected fixture database scope')
        config['dsn'] = source._replace(netloc=source.netloc.rsplit('@', 1)[0] + '@' + address).geturl()
        private_json(path, config)


def renew_trust():
    for name in ('master-tls', 'license-tls'):
        refresh_trust(UI / name)
    path = UI / 'test-only-browser-ca.pem'
    path.write_bytes((UI / 'master-tls/test-only-ca.pem').read_bytes() + (UI / 'license-tls/test-only-ca.pem').read_bytes())
    path.chmod(0o600)
    print('TEST ONLY certificates renewed; existing leaf keys and databases preserved')


def serve():
    state = json.loads((UI / 'reuse.json').read_text()); owned(state)
    processes, logs = [], []
    def stop(_signal, _frame):
        raise KeyboardInterrupt
    signal.signal(signal.SIGINT, stop); signal.signal(signal.SIGTERM, stop)
    try:
        for name in ('license api', 'master HTTPS api'):
            log = (LOGS / (name.replace(' ', '-') + '.log')).open('a'); logs.append(log)
            processes.append(subprocess.Popen([sys.executable, str(ROOT / 'scripts/e2e/reuse.py'), str(UI), name], cwd=ROOT, stdout=log, stderr=subprocess.STDOUT, start_new_session=True))
        context = ssl.create_default_context(cafile=str(UI / 'test-only-browser-ca.pem'))
        deadline = time.monotonic() + 45
        while True:
            if any(p.poll() is not None for p in processes): raise RuntimeError('browser service exited; inspect logs')
            try:
                with urllib.request.urlopen('https://localhost:7812/api/admin/v1/captcha', context=context, timeout=3) as response:
                    if response.status == 200: break
            except OSError:
                pass
            if time.monotonic() >= deadline: raise RuntimeError('browser startup timed out')
            time.sleep(.25)
        print('READY: https://localhost:7812/admin/', flush=True)
        while all(p.poll() is None for p in processes): time.sleep(1)
    except KeyboardInterrupt:
        pass
    finally:
        signal.signal(signal.SIGINT, signal.SIG_IGN); signal.signal(signal.SIGTERM, signal.SIG_IGN)
        for p in processes:
            if p.poll() is None: p.terminate()
        for p in processes:
            try: p.wait(timeout=20)
            except subprocess.TimeoutExpired: p.kill(); p.wait()
        for log in logs: log.close()
        print('owned browser processes stopped; retained data untouched', flush=True)


if __name__ == '__main__':
    try:
        mode = sys.argv[1:]
        if mode == ['prepare']: prepare()
        elif mode == ['build']: build()
        elif mode == ['serve']: serve()
        elif mode == ['start-stores']: stores(True)
        elif mode == ['stop-stores']: stores(False)
        elif mode == ['refresh-endpoints']: refresh_endpoints()
        elif mode == ['renew-trust']: renew_trust()
        else: raise RuntimeError('usage: m403_lines_runtime.py prepare|build|serve|start-stores|stop-stores|refresh-endpoints|renew-trust')
    except (RuntimeError, OSError, subprocess.SubprocessError) as error:
        print('M4-03 fixture: ' + str(error), file=sys.stderr)
        raise SystemExit(1)
