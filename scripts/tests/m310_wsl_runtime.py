#!/usr/bin/env python3
"""M3-10 WSL auxiliary fixture: real signed packages and isolated databases.

This local controller never treats WSL as dual-VM acceptance. Its prepare/serve
commands do not connect to nodes; remote operations require separate explicit
owner authorization and the normal unmodified installer.
"""
import base64
import hashlib
import importlib.util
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
import tempfile
import time
import urllib.error
import urllib.request
from urllib.parse import urlunsplit

ROOT = Path(__file__).resolve().parents[2]
REVIEW = ROOT / 'frontend/admin/vue-vben/.cache/review'
SOURCE = REVIEW / 'M3-10-install-page-final/ui'
FINAL = REVIEW / 'M3-10-wsl-final'
UI = FINAL / 'ui'
LOGS = ROOT / 'dist/validation/M3-10'
VERSION = '1.10.1'
DATABASES = {'license api': 'cdn_go_m310_wsl_license',
             'master HTTPS api': 'cdn_go_m310_wsl'}


def load_helper():
    spec = importlib.util.spec_from_file_location('m310_page', ROOT / 'scripts/tests/m310_install_page_runtime.py')
    helper = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(helper)
    return helper


page = load_helper()
run, private_json = page.run, page.private_json


class API:
    def __init__(self):
        self.context = ssl.create_default_context(cafile=str(UI / 'test-only-browser-ca.pem'))
        self.runtime = json.loads((UI / 'runtime.json').read_text())
        self.token = ''

    def request(self, path, value=None):
        headers = {'Content-Type': 'application/json'}
        if self.token:
            headers['Authorization'] = 'Bearer ' + self.token
        request = urllib.request.Request('https://localhost:7806' + path,
                  data=None if value is None else json.dumps(value).encode(), headers=headers)
        try:
            with urllib.request.urlopen(request, context=self.context, timeout=15) as response:
                return json.load(response)
        except urllib.error.HTTPError as error:
            raise RuntimeError('fixture API failed: ' + path + ' HTTP ' + str(error.code)) from None

    def login(self):
        captcha = self.request('/api/admin/v1/captcha')
        answer = run(['docker', 'exec', self.runtime['redisContainer'], 'redis-cli', '--raw', 'GET', self.runtime['captchaPrefix'] + captcha['captchaId']], text=True).strip()
        # Use the real credential transport helper, never put a password in argv.
        with tempfile.TemporaryDirectory(prefix='cdn-go-m310-credential-') as work:
            source = Path(work) / 'encode.go'
            source.write_text('package main\nimport("encoding/base64";"io";"os";"github.com/tx7do/go-utils/crypto")\nfunc main(){p,e:=io.ReadAll(os.Stdin);if e!=nil{panic(e)};v,e:=crypto.AesEncrypt(p,crypto.DefaultAESKey,nil);if e!=nil{panic(e)};os.Stdout.WriteString(base64.StdEncoding.EncodeToString(v))}\n')
            credential = run(['go', 'run', str(source)], input=self.runtime['password'].encode(), cwd=ROOT / 'backend').decode()
        headers = {'Content-Type': 'application/json', 'X-Captcha-Id': captcha['captchaId'], 'X-Captcha-Value': answer}
        body = {'grant_type': 'password', 'username': 'admin', 'password': credential}
        request = urllib.request.Request('https://localhost:7806/api/admin/v1/login', data=json.dumps(body).encode(), headers=headers)
        with urllib.request.urlopen(request, context=self.context, timeout=15) as response:
            self.token = json.load(response)['access_token']
        self.request('/api/admin/v1/license-runtime/check', {})


def prepare():
    if FINAL.exists():
        raise RuntimeError('existing WSL fixture: inspect/reuse it; never overwrite')
    if not (SOURCE.parent / 'SUCCESS').exists():
        raise RuntimeError('passed page source required')
    state = json.loads((SOURCE / 'reuse.json').read_text())
    postgres = next(x for x in state['containers'] if x.endswith('-postgres'))
    for name in state['containers']:
        label = run(['docker', 'inspect', '--format', '{{index .Config.Labels "cdn-go.e2e.run"}}', name], text=True).strip()
        if label != state['runId'] or not name.startswith('cdn-go-e2e-' + state['runId'] + '-'):
            raise RuntimeError('source container ownership mismatch')
        run(['docker', 'start', name])
    deadline = time.monotonic() + 30
    while subprocess.run(['docker', 'exec', postgres, 'pg_isready', '-U', 'e2e'], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode:
        if time.monotonic() >= deadline:
            raise RuntimeError('PostgreSQL startup timeout')
        time.sleep(.25)
    FINAL.mkdir(mode=0o700)
    (FINAL / 'PENDING').write_text('WSL auxiliary validation; not real VM acceptance\n')
    shutil.copytree(SOURCE, UI, ignore=shutil.ignore_patterns('playwright-results', '*.log', 'reuse-configs'))
    ports = {'7790': '7810', '7796': '7806', '7797': '7807', '7798': '7808'}
    for path in UI.rglob('*'):
        if path.is_file() and path.suffix in ('.json', '.yaml'):
            raw = path.read_text().replace(str(SOURCE), str(UI))
            for old, new in ports.items():
                raw = raw.replace(':' + old, ':' + new)
            path.write_text(raw)
            path.chmod(0o600)
    state = json.loads((UI / 'reuse.json').read_text())
    for service, target in DATABASES.items():
        saved = state['services'][service]
        config = Path(saved['args'][saved['args'].index('--conf') + 1]) / 'fixture.yaml'
        raw = config.read_text()
        dsn = page.database_source(raw)
        template = dsn.path.lstrip('/')
        if not re.fullmatch(r'[a-z0-9_]+', template):
            raise RuntimeError('unsafe source database name')
        run(['docker', 'exec', postgres, 'psql', '-U', 'e2e', '-d', 'postgres', '-v', 'ON_ERROR_STOP=1', '-c', f'CREATE DATABASE {target} WITH TEMPLATE {template}'])
        raw = re.sub(r'(?m)^(\s*source:\s*)("(?:[^"\\]|\\.)*")\s*$', lambda m: m[1] + json.dumps(urlunsplit(dsn._replace(path='/' + target))), raw)
        config.write_text(raw)
    state['databases'] = list(DATABASES.values())
    # Distinct test release/config/grant roots; all are TEST ONLY materials.
    artifacts = UI / 'test-only-wsl-artifacts'
    artifacts.mkdir(mode=0o700)
    key, public = artifacts / 'test-only-release.pem', artifacts / 'test-only-release-public.pem'
    run(['openssl', 'genpkey', '-algorithm', 'ED25519', '-out', str(key)])
    run(['openssl', 'pkey', '-in', str(key), '-pubout', '-out', str(public)])
    key.chmod(0o600)
    public.chmod(0o600)
    release = artifacts / VERSION
    release.mkdir(mode=0o700)
    agent = release / 'cdn-agent-linux-amd64'
    env = dict(os.environ, CGO_ENABLED='0', GOOS='linux', GOARCH='amd64')
    LOGS.mkdir(parents=True, exist_ok=True)
    with (LOGS / 'wsl-agent-build.log').open('w') as log:
        if subprocess.run(['go', 'build', '-trimpath', '-ldflags=-X main.version=' + VERSION, '-o', str(agent), './cmd/cdn-agent'], cwd=ROOT / 'agent', env=env, stdout=log, stderr=subprocess.STDOUT).returncode:
            raise RuntimeError('WSL Agent build failed; inspect log')
    components = {'agent': agent.name,
                  'openresty': 'cdn-openresty-1.31.1.1-cdn.1-linux-amd64.tar.gz',
                  'filebeat': 'filebeat-9.5.4-linux-x86_64.tar.gz'}
    archive = ROOT / 'dist/node-cache' / components['filebeat']
    if hashlib.sha512(archive.read_bytes()).hexdigest() != Path(str(archive) + '.sha512').read_text().split()[0]:
        raise RuntimeError('Filebeat vendor digest mismatch')
    for component, name in components.items():
        if component != 'agent':
            shutil.copyfile(ROOT / ('dist/edge' if component == 'openresty' else 'dist/node-cache') / name, release / name)
        (release / name).chmod(0o600)
    files = [{'name': name, 'sha256': hashlib.sha256((release / name).read_bytes()).hexdigest(), 'size': (release / name).stat().st_size} for name in components.values()]
    manifest = {'schema': 'v1', 'version': VERSION, 'channel': 'stable',
                'published_at': '2026-10-24T00:00:00Z', 'minimum_upgrade_version': '0.0.0', 'files': files}
    canonical = json.dumps(manifest, separators=(',', ':'), sort_keys=True).encode()
    message, signature = artifacts / '.sign-message', artifacts / '.signature'
    try:
        message.write_bytes(b'cdn-go-release-manifest-v1\n' + canonical)
        run(['openssl', 'pkeyutl', '-sign', '-inkey', str(key), '-rawin', '-in', str(message), '-out', str(signature)])
        private_json(release / 'manifest.json', {'manifest': manifest, 'signature': base64.urlsafe_b64encode(signature.read_bytes()).decode().rstrip('=')})
    finally:
        message.unlink(missing_ok=True)
        signature.unlink(missing_ok=True)
    private_json(artifacts / 'catalog.json', {'releases': [{'version': VERSION, 'components': components}]})
    saved = state['services']['master HTTPS api']['environment']
    saved['CDN_MASTER_NODE_CATALOG_FILE'] = str(artifacts / 'catalog.json')
    saved['CDN_MASTER_RELEASE_PUBLIC_KEY_FILE'] = str(public)
    saved['CDN_MASTER_COMMUNICATION_PUBLIC_URL'] = 'https://127.0.0.1:7808'
    state['services'] = {k: v for k, v in state['services'].items() if k in DATABASES}
    private_json(UI / 'reuse.json', state)
    page.refresh_trust(UI / 'master-tls')
    page.refresh_trust(UI / 'license-tls')
    (UI / 'test-only-browser-ca.pem').write_bytes((UI / 'master-tls/test-only-ca.pem').read_bytes() + (UI / 'license-tls/test-only-ca.pem').read_bytes())
    (UI / 'test-only-browser-ca.pem').chmod(0o600)
    private_json(FINAL / 'materials.json', {'version': VERSION, 'files': files,
                 'databases': list(DATABASES.values()), 'evidence': 'WSL auxiliary only; dual real VM acceptance pending'})
    print('prepared independent WSL databases and real signed three-component package set')


def serve():
    if not (UI / 'reuse.json').exists():
        raise RuntimeError('prepare fixture first')
    for port in (7810, 7806, 7807, 7808):
        with socket.socket() as probe:
            probe.settimeout(1)
            if probe.connect_ex(('127.0.0.1', port)) == 0:
                raise RuntimeError('fixture port already occupied: ' + str(port))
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
        for service in DATABASES:
            log = (LOGS / ('wsl-' + service.split()[0] + '-api.log')).open('a')
            logs.append(log)
            processes.append(subprocess.Popen([sys.executable, str(ROOT / 'scripts/e2e/reuse.py'), str(UI), service], cwd=ROOT, stdout=log, stderr=subprocess.STDOUT, start_new_session=True))
        context = ssl.create_default_context(cafile=str(UI / 'test-only-browser-ca.pem'))
        deadline = time.monotonic() + 45
        while True:
            if any(p.poll() is not None for p in processes):
                raise RuntimeError('WSL fixture service exited; inspect API logs')
            try:
                with urllib.request.urlopen('https://localhost:7806/api/admin/v1/captcha', context=context, timeout=3) as response:
                    if response.status == 200:
                        break
            except OSError:
                pass
            if time.monotonic() >= deadline:
                raise RuntimeError('WSL fixture startup timeout')
            time.sleep(.25)
        print('READY: isolated WSL test master at https://localhost:7806, communication 7808', flush=True)
        while all(p.poll() is None for p in processes):
            time.sleep(1)
    except KeyboardInterrupt:
        pass
    finally:
        signal.signal(signal.SIGINT, signal.SIG_IGN)
        signal.signal(signal.SIGTERM, signal.SIG_IGN)
        for process in processes:
            if process.poll() is None:
                process.terminate()
        for process in processes:
            try:
                process.wait(timeout=20)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait()
        for log in logs:
            log.close()
        print('WSL fixture API processes stopped; data retained', flush=True)


def reuse():
    """Read original successful records and packages; never reissue or reinstall."""
    api = API()
    api.login()
    before = json.loads((FINAL / 'before.json').read_text())
    nodes = api.request('/api/admin/v1/nodes')
    intents = api.request('/api/admin/v1/install-tokens')
    if int(nodes['total']) != int(before['nodes']['total']) + 2 or int(intents['total']) != int(before['intents']['total']) + 2:
        raise RuntimeError('WSL dataset unexpectedly gained/lost nodes or intents')
    ids = []
    for port in (22, 22001):
        saved = json.loads((FINAL / ('node-' + str(port) + '.json')).read_text())
        if saved['phase'] != 'PURGED':
            raise RuntimeError('WSL node cleanup incomplete')
        node_id = str(saved['facts']['node_id'])
        node = api.request('/api/admin/v1/nodes/' + node_id)
        intent = api.request('/api/admin/v1/install-tokens/' + str(saved['intent']['id']))
        if node['status'] != 'NODE_STATUS_PENDING_INIT' or node['mainIp'] != saved['main_ip'] or str(intent['consumedNodeId']) != node_id:
            raise RuntimeError('original WSL registration/consumption record changed')
        ids.append(node_id)
    if len(set(ids)) != 2:
        raise RuntimeError('WSL nodes did not have independent identities')
    catalog = api.request('/api/admin/v1/node-releases')
    if not catalog['installationReady'] or catalog['items'][0]['version'] != VERSION:
        raise RuntimeError('original verified package set unavailable')
    result = {'node_ids': ids, 'nodes_total': nodes['total'], 'intents_total': intents['total'],
              'evidence': 'WSL auxiliary only; dual real VM acceptance pending',
              'reused': 'original node IDs, consumed intents, trust and exact signed real packages'}
    private_json(FINAL / 'reuse-result.json', result)
    print('PASS: original two WSL node/consumed-intent records and signed packages reused; no issuance or reinstall')


if __name__ == '__main__':
    try:
        if sys.argv[1:] == ['prepare']:
            prepare()
        elif sys.argv[1:] == ['serve']:
            serve()
        elif sys.argv[1:] == ['--reuse']:
            reuse()
        else:
            raise RuntimeError('usage: m310_wsl_runtime.py prepare|serve|--reuse')
    except (RuntimeError, OSError, subprocess.SubprocessError) as error:
        print('M3-10 WSL fixture: ' + str(error), file=sys.stderr)
        raise SystemExit(1)
