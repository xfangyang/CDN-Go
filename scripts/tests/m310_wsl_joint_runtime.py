#!/usr/bin/env python3
"""M3-10 second WSL round: isolated init/publication/rollback/Filebeat evidence."""
import base64
import copy
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import signal
import socket
import ssl
import subprocess
import sys
import time
import urllib.error
import urllib.request
from urllib.parse import urlunsplit

import m310_wsl_runtime as common

ROOT, REVIEW, LOGS = common.ROOT, common.REVIEW, common.LOGS
SOURCE = REVIEW / 'M3-10-install-page-final/ui'
PACKAGES = REVIEW / 'M3-10-wsl-final'
FINAL = REVIEW / 'M3-10-wsl-joint-final'
UI = FINAL / 'ui'
VERSION = common.VERSION
DATABASES = {'license api': 'cdn_go_m310_joint_license', 'master HTTPS api': 'cdn_go_m310_joint'}
run, private_json = common.run, common.private_json


def select_fixture():
    common.FINAL, common.UI = FINAL, UI


def es_state():
    value = json.loads((REVIEW / 'M3-07-final/es/private.json').read_text())
    address = run(['docker', 'port', value['container'], '9200/tcp'], text=True).strip()
    if not re.fullmatch(r'127\.0\.0\.1:[1-9][0-9]{0,4}', address):
        raise RuntimeError('ES must be published on loopback')
    return value, address


def es_request(method, path, body=None):
    state, address = es_state()
    authorization = base64.b64encode((state['username'] + ':' + state['master_password']).encode()).decode()
    req = urllib.request.Request('https://' + address + path, method=method,
          data=None if body is None else json.dumps(body).encode(),
          headers={'Content-Type': 'application/json', 'Authorization': 'Basic ' + authorization})
    context = ssl.create_default_context(cafile=state['ca_file'])
    try:
        with urllib.request.urlopen(req, context=context, timeout=12) as response:
            return response.status, json.load(response)
    except urllib.error.HTTPError as error:
        return error.code, None


def prepare():
    if FINAL.exists():
        raise RuntimeError('existing joint fixture: inspect/reuse it; never overwrite')
    if not (PACKAGES / 'SUCCESS').exists() or not (SOURCE.parent / 'SUCCESS').exists():
        raise RuntimeError('prior passed fixtures required')
    state = json.loads((SOURCE / 'reuse.json').read_text())
    postgres = next(x for x in state['containers'] if x.endswith('-postgres'))
    old_redis = next(x for x in state['containers'] if x.endswith('-redis'))
    for name in state['containers']:
        if run(['docker', 'inspect', '--format', '{{index .Config.Labels "cdn-go.e2e.run"}}', name], text=True).strip() != state['runId']:
            raise RuntimeError('source dependency ownership mismatch')
    run(['docker', 'start', postgres])
    deadline = time.monotonic() + 30
    while subprocess.run(['docker', 'exec', postgres, 'pg_isready', '-U', 'e2e'], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode:
        if time.monotonic() > deadline:
            raise RuntimeError('PostgreSQL startup timeout')
        time.sleep(.25)
    FINAL.mkdir(mode=0o700)
    (FINAL / 'PENDING').write_text('authorized second WSL auxiliary round; not dual VM acceptance\n')
    shutil.copytree(SOURCE, UI, ignore=shutil.ignore_patterns('playwright-results', '*.log', 'reuse-configs'))
    for path in UI.rglob('*'):
        if path.is_file() and path.suffix in ('.json', '.yaml'):
            raw = path.read_text().replace(str(SOURCE), str(UI))
            for old, new in {'7790': '7810', '7796': '7806', '7797': '7807', '7798': '7808'}.items():
                raw = raw.replace(':' + old, ':' + new)
            path.write_text(raw)
            path.chmod(0o600)
    state = json.loads((UI / 'reuse.json').read_text())
    # A private Redis prevents this round's task worker consuming historical queues.
    redis = 'cdn-go-e2e-' + state['runId'] + '-m310-joint-redis'
    image = run(['docker', 'inspect', '--format', '{{.Config.Image}}', old_redis], text=True).strip()
    run(['docker', 'create', '--name', redis, '--label', 'cdn-go.e2e.run=' + state['runId'], '--label', 'cdn-go.m310.scope=joint', '-p', '127.0.0.1::6379', image])
    run(['docker', 'start', redis])
    state['containers'] = [postgres, redis]
    for service, target in DATABASES.items():
        saved = state['services'][service]
        config = Path(saved['args'][saved['args'].index('--conf') + 1]) / 'fixture.yaml'
        raw = config.read_text()
        dsn = common.page.database_source(raw)
        source = dsn.path.lstrip('/')
        if not re.fullmatch(r'[a-z0-9_]+', source):
            raise RuntimeError('unsafe source database')
        run(['docker', 'exec', postgres, 'psql', '-U', 'e2e', '-d', 'postgres', '-v', 'ON_ERROR_STOP=1', '-c', f'CREATE DATABASE {target} WITH TEMPLATE {source}'])
        raw = re.sub(r'(?m)^(\s*source:\s*)("(?:[^"\\]|\\.)*")\s*$', lambda m: m[1] + json.dumps(urlunsplit(dsn._replace(path='/' + target))), raw)
        config.write_text(raw)
    # Reset only this new clone's node/test work, keeping auth/license/area inputs.
    sql = "TRUNCATE cdn_node,cdn_install_token,cdn_outbox,cdn_system_task,cdn_usage_minute,cdn_scoped_setting RESTART IDENTITY CASCADE; SELECT setval(pg_get_serial_sequence('cdn_node','id'),9331000,true);"
    run(['docker', 'exec', postgres, 'psql', '-U', 'e2e', '-d', DATABASES['master HTTPS api'], '-v', 'ON_ERROR_STOP=1', '-c', sql])
    shutil.copytree(PACKAGES / 'ui/test-only-wsl-artifacts', UI / 'test-only-wsl-artifacts')
    shutil.copytree(PACKAGES / 'dependencies', FINAL / 'dependencies')
    finish_preparation(state)
    build_agent()


def finish_preparation(state):
    environment = state['services']['master HTTPS api']['environment']
    environment['CDN_MASTER_NODE_CATALOG_FILE'] = str(UI / 'test-only-wsl-artifacts/catalog.json')
    environment['CDN_MASTER_RELEASE_PUBLIC_KEY_FILE'] = str(UI / 'test-only-wsl-artifacts/test-only-release-public.pem')
    environment['CDN_MASTER_COMMUNICATION_PUBLIC_URL'] = 'https://127.0.0.1:7808'
    environment['CDN_MASTER_ES_FIREWALL_MODE'] = 'EXTERNAL'
    es = json.loads((REVIEW / 'M3-07-final/es/private.json').read_text())
    run(['docker', 'start', es['container']])
    es, address = es_state()
    environment.update(CDN_MASTER_ES_URL='https://' + address, CDN_MASTER_ES_CA_FILE=es['ca_file'],
                       CDN_MASTER_ES_USERNAME=es['username'], CDN_MASTER_ES_PASSWORD=es['master_password'])
    state['services'] = {key: value for key, value in state['services'].items() if key in DATABASES}
    task = copy.deepcopy(state['services']['master HTTPS api'])
    task['args'][0] = 'task'
    state['services']['master task'] = task
    state['databases'] = list(DATABASES.values())
    private_json(UI / 'reuse.json', state)
    runtime = json.loads((UI / 'runtime.json').read_text())
    runtime['redisContainer'] = next(x for x in state['containers'] if x.endswith('-redis'))
    private_json(UI / 'runtime.json', runtime)
    # Keep leaf SPKIs; refresh only this round's private temporary CAs/certificates.
    common.page.refresh_trust(UI / 'master-tls')
    common.page.refresh_trust(UI / 'license-tls')
    trust = UI / 'test-only-browser-ca.pem'
    trust.write_bytes((UI / 'master-tls/test-only-ca.pem').read_bytes() + (UI / 'license-tls/test-only-ca.pem').read_bytes())
    trust.chmod(0o600)
    private_json(FINAL / 'materials.json', {'version': VERSION, 'node_id_start': 9331001,
                 'databases': list(DATABASES.values()), 'redis': next(x for x in state['containers'] if x.endswith('-redis')),
                 'evidence': 'WSL auxiliary init/publication/rollback/Filebeat; dual real VM pending'})
    print('prepared isolated joint databases/Redis, reused exact real signed packages; historical datasets unchanged')


def build_agent():
    if (FINAL / 'SUCCESS').exists() or list(FINAL.glob('node-*.json')):
        raise RuntimeError('only an empty, pending candidate may rebuild its immutable release')
    artifacts = UI / 'test-only-wsl-artifacts'
    release = artifacts / VERSION
    program = release / 'cdn-agent-linux-amd64'
    env = dict(os.environ, CGO_ENABLED='0', GOOS='linux', GOARCH='amd64')
    run(['go', 'build', '-trimpath', '-ldflags=-X main.version=' + VERSION,
         '-o', str(program), './cmd/cdn-agent'], cwd=ROOT / 'agent', env=env)
    program.chmod(0o600)
    envelope = json.loads((release / 'manifest.json').read_text())
    manifest = envelope['manifest']
    for row in manifest['files']:
        path = release / row['name']
        row.update(sha256=hashlib.sha256(path.read_bytes()).hexdigest(), size=path.stat().st_size)
    message, signature = artifacts / '.sign-message', artifacts / '.signature'
    try:
        message.write_bytes(b'cdn-go-release-manifest-v1\n' + json.dumps(manifest, separators=(',', ':'), sort_keys=True).encode())
        run(['openssl', 'pkeyutl', '-sign', '-inkey', str(artifacts / 'test-only-release.pem'),
             '-rawin', '-in', str(message), '-out', str(signature)])
        private_json(release / 'manifest.json', {'manifest': manifest,
                     'signature': base64.urlsafe_b64encode(signature.read_bytes()).decode().rstrip('=')})
    finally:
        message.unlink(missing_ok=True)
        signature.unlink(missing_ok=True)
    saved = json.loads((FINAL / 'materials.json').read_text())
    saved.update(files=manifest['files'], agent_source='current M3-10 candidate including pre-owned nginx bootstrap resources')
    private_json(FINAL / 'materials.json', saved)
    print('built current Linux Agent and signed this empty joint candidate; historical releases unchanged')


def serve():
    for port in (7810, 7806, 7807, 7808):
        with socket.socket() as probe:
            probe.settimeout(1)
            if probe.connect_ex(('127.0.0.1', port)) == 0:
                raise RuntimeError('joint fixture port occupied: ' + str(port))
    state = json.loads((UI / 'reuse.json').read_text())
    es = json.loads((REVIEW / 'M3-07-final/es/private.json').read_text())
    run(['docker', 'start', es['container']])
    _, address = es_state()
    deadline = time.monotonic() + 45
    while True:
        try:
            status, _ = es_request('GET', '/')
            if status == 200:
                break
        except OSError:
            pass
        if time.monotonic() >= deadline:
            raise RuntimeError('retained TLS ES did not become ready')
        time.sleep(.25)
    changed = False
    for service in ('master HTTPS api', 'master task'):
        environment = state['services'][service]['environment']
        if environment['CDN_MASTER_ES_URL'] != 'https://' + address:
            environment['CDN_MASTER_ES_URL'] = 'https://' + address
            changed = True
    if changed:
        private_json(UI / 'reuse.json', state)
    pid_file = FINAL / 'controller.pid'
    descriptor = os.open(pid_file, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(descriptor, 'w') as file:
        file.write(str(os.getpid()))
        receipt = os.fstat(file.fileno())
    processes, logs = [], []
    stopping = False
    def stop(_sig, _frame):
        nonlocal stopping
        if not stopping:
            stopping = True
            raise KeyboardInterrupt
    signal.signal(signal.SIGINT, stop)
    signal.signal(signal.SIGTERM, stop)
    try:
        for service in ('license api', 'master HTTPS api', 'master task'):
            log = (LOGS / ('joint-' + service.replace(' ', '-') + '.log')).open('a')
            logs.append(log)
            processes.append(subprocess.Popen([sys.executable, str(ROOT / 'scripts/e2e/reuse.py'), str(UI), service], cwd=ROOT, stdout=log, stderr=subprocess.STDOUT, start_new_session=True))
        context = ssl.create_default_context(cafile=str(UI / 'test-only-browser-ca.pem'))
        deadline = time.monotonic() + 45
        while True:
            if any(p.poll() is not None for p in processes):
                raise RuntimeError('joint service exited; inspect dedicated logs')
            try:
                with urllib.request.urlopen('https://localhost:7806/api/admin/v1/captcha', context=context, timeout=3) as response:
                    if response.status == 200:
                        break
            except OSError:
                pass
            if time.monotonic() > deadline:
                raise RuntimeError('joint fixture startup timeout')
            time.sleep(.25)
        print('READY: joint real API/task/license and isolated Redis; Ctrl-C stops only owned processes', flush=True)
        while all(p.poll() is None for p in processes):
            time.sleep(1)
    except KeyboardInterrupt:
        pass
    finally:
        signal.signal(signal.SIGINT, signal.SIG_IGN)
        signal.signal(signal.SIGTERM, signal.SIG_IGN)
        for p in processes:
            if p.poll() is None:
                p.terminate()
        for p in processes:
            try:
                p.wait(timeout=20)
            except subprocess.TimeoutExpired:
                p.kill()
                p.wait()
        for log in logs:
            log.close()
        current = pid_file.lstat()
        if (current.st_dev, current.st_ino) == (receipt.st_dev, receipt.st_ino):
            pid_file.unlink()
        print('joint owned service processes stopped; final data retained', flush=True)


if __name__ == '__main__':
    try:
        if sys.argv[1:] == ['prepare']:
            prepare()
        elif sys.argv[1:] == ['serve']:
            serve()
        elif sys.argv[1:] == ['build-agent']:
            build_agent()
        else:
            raise RuntimeError('usage: m310_wsl_joint_runtime.py prepare|build-agent|serve')
    except (RuntimeError, OSError, subprocess.SubprocessError) as error:
        print('M3-10 WSL joint fixture: ' + str(error), file=sys.stderr)
        raise SystemExit(1)
