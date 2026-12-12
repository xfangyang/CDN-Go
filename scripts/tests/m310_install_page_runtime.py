#!/usr/bin/env python3
"""Isolated M3-10 installation-page fixture; reuses passed M3-11 inputs by copying.

Never modifies the source review databases or starts node/systemd services.
"""
import base64
import json
import os
from pathlib import Path
import re
import shutil
import signal
import ssl
import subprocess
import sys
import time
import urllib.request
from urllib.parse import urlsplit, urlunsplit

ROOT = Path(__file__).resolve().parents[2]
REVIEW = ROOT / 'frontend/admin/vue-vben/.cache/review'
SOURCE = REVIEW / 'M3-11-final/ui'
FINAL = REVIEW / 'M3-10-install-page-final'
UI = FINAL / 'ui'
LOGS = ROOT / 'dist/validation/M3-10'


def run(args, **kwargs):
    result = subprocess.run(args, stdout=subprocess.PIPE, stderr=subprocess.PIPE, **kwargs)
    if result.returncode:
        raise RuntimeError('fixture command failed: ' + Path(args[0]).name)
    return result.stdout


def private_json(path, value):
    path.write_text(json.dumps(value, indent=2))
    path.chmod(0o600)


def database_source(raw):
    rows = re.findall(r'(?m)^\s*source:\s*("(?:[^"\\]|\\.)*")\s*$', raw)
    if len(rows) != 1:
        raise RuntimeError('one fixture PostgreSQL source required')
    return urlsplit(json.loads(rows[0]))


def refresh_trust(directory):
    """Keep the existing TEST ONLY leaf/SPKI, renew the disposable CA and cert."""
    ca = directory / 'test-only-ca.pem'
    leaf = directory / 'test-only-cert.pem'
    key = directory / 'test-only-key.pem'
    issuer, request, extensions = directory / '.issuer', directory / '.request', directory / '.extensions'
    try:
        run(['openssl', 'req', '-new', '-x509', '-newkey', 'ed25519', '-nodes', '-days', '1', '-subj', '/CN=TEST ONLY M310 installation page CA', '-addext', 'basicConstraints=critical,CA:TRUE', '-addext', 'keyUsage=critical,keyCertSign,cRLSign', '-keyout', str(issuer), '-out', str(ca)])
        run(['openssl', 'req', '-new', '-key', str(key), '-subj', '/CN=TEST ONLY M310 isolated browser', '-out', str(request)])
        extensions.write_text('basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature\nextendedKeyUsage=serverAuth\nsubjectAltName=DNS:localhost,DNS:admin.cdn.test,DNS:user.cdn.test,IP:127.0.0.1\n')
        run(['openssl', 'x509', '-req', '-in', str(request), '-CA', str(ca), '-CAkey', str(issuer), '-set_serial', '310', '-days', '1', '-extfile', str(extensions), '-out', str(leaf)])
        ca.chmod(0o600)
        leaf.chmod(0o600)
    finally:
        for p in (issuer, request, extensions):
            p.unlink(missing_ok=True)


def prepare():
    if FINAL.exists():
        raise RuntimeError('existing page fixture: reuse it; do not overwrite')
    if not (REVIEW / 'M3-11-final/UI_SUCCESS').exists():
        raise RuntimeError('passed source UI fixture required')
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
            raise RuntimeError('fixture PostgreSQL did not become ready')
        time.sleep(0.25)
    FINAL.mkdir(mode=0o700)
    (FINAL / 'PENDING').write_text('local browser validation in progress; not VM evidence\n')
    shutil.copytree(SOURCE, UI, ignore=shutil.ignore_patterns('playwright-results', '*.log', 'reuse-configs'))
    for p in UI.rglob('*'):
        if p.is_file() and p.suffix in ('.json', '.yaml'):
            p.write_text(p.read_text().replace(str(SOURCE), str(UI)))
            p.chmod(0o600)
    state = json.loads((UI / 'reuse.json').read_text())
    state['services'] = {k: v for k, v in state['services'].items() if k in ('license api', 'master HTTPS api')}
    targets = {'license api': 'cdn_go_m310_page_license', 'master HTTPS api': 'cdn_go_m310_page'}
    # Clone stopped source databases, not their stale manifest aliases.
    for name, target in targets.items():
        service = state['services'][name]
        config = Path(service['args'][service['args'].index('--conf') + 1]) / 'fixture.yaml'
        raw = config.read_text()
        source = database_source(raw)
        template = source.path.lstrip('/')
        if not re.fullmatch(r'[a-z0-9_]+', template):
            raise RuntimeError('unsafe source database name')
        run(['docker', 'exec', postgres, 'psql', '-U', 'e2e', '-d', 'postgres', '-v', 'ON_ERROR_STOP=1', '-c', f'CREATE DATABASE {target} WITH TEMPLATE {template}'])
        dsn = urlunsplit(source._replace(path='/' + target))
        raw = re.sub(r'(?m)^(\s*source:\s*)("(?:[^"\\]|\\.)*")\s*$', lambda m: m[1] + json.dumps(dsn), raw)
        if name == 'master HTTPS api':
            raw = raw.replace('127.0.0.1:7795', '127.0.0.1:7796')
            raw = re.sub(r'(?m)^(  http_address: ).*$', r'\1"127.0.0.1:7797"', raw)
            raw = re.sub(r'(?m)^(    address: ).*$', r'\1"127.0.0.1:7798"', raw)
            service['environment']['CDN_MASTER_COMMUNICATION_PUBLIC_URL'] = 'https://127.0.0.1:7798'
            for key in list(service['environment']):
                if key.startswith('CDN_MASTER_ES_'):
                    del service['environment'][key]
        config.write_text(raw)
        config.chmod(0o600)
    state['databases'] = list(targets.values())
    private_json(UI / 'reuse.json', state)
    refresh_trust(UI / 'master-tls')
    refresh_trust(UI / 'license-tls')
    trust = (UI / 'master-tls/test-only-ca.pem').read_bytes() + (UI / 'license-tls/test-only-ca.pem').read_bytes()
    (UI / 'test-only-browser-ca.pem').write_bytes(trust)
    (UI / 'test-only-browser-ca.pem').chmod(0o600)
    runtime = json.loads((UI / 'runtime.json').read_text())
    runtime.update(masterTLSURL='https://localhost:7796/', masterCommunicationURL='https://127.0.0.1:7798', masterHTTPURL='http://localhost:7797', masterCAFile=str(UI / 'test-only-browser-ca.pem'))
    private_json(UI / 'runtime.json', runtime)
    build_native()
    print('prepared isolated page fixture; source databases unchanged; no node installation')


def build_native():
    if not (UI / 'reuse.json').exists():
        raise RuntimeError('prepare the isolated page fixture first')
    # Export only the public key from the retained TEST ONLY signing material.
    # The private value never enters arguments, build flags, logs or metadata.
    der = run(['openssl', 'pkey', '-in', str(UI / 'license-test-only-signing.pem'), '-pubout', '-outform', 'DER'])
    if len(der) != 44 or der[:12] != bytes.fromhex('302a300506032b6570032100'):
        raise RuntimeError('TEST ONLY grant public key is not Ed25519')
    key = base64.urlsafe_b64encode(der[-32:]).decode().rstrip('=')
    LOGS.mkdir(parents=True, exist_ok=True)
    with (LOGS / 'page-native-build.log').open('w') as log:
        command = ['go', 'build', '-tags=development', '-trimpath', '-ldflags=-X cdn-go/pkg/licenseclient.VerificationKey=' + key, '-o', str(UI / 'run/cdn-master'), './app/admin/service/cmd/server']
        if subprocess.run(command, cwd=ROOT / 'backend', stdout=log, stderr=subprocess.STDOUT).returncode:
            raise RuntimeError('page native build failed; inspect page-native-build.log')
    print('built current page master with TEST ONLY grant verification key')


def serve():
    if not (UI / 'reuse.json').exists():
        raise RuntimeError('prepare the isolated page fixture first')
    processes, logs = [], []
    pointer = ROOT / 'frontend/admin/vue-vben/.cache/m0-02/runtime.json'
    pointer_receipt = None
    stopping = False
    def stop(_signum, _frame):
        nonlocal stopping
        if stopping:
            return
        stopping = True
        raise KeyboardInterrupt
    signal.signal(signal.SIGINT, stop)
    signal.signal(signal.SIGTERM, stop)
    try:
        for service in ('license api', 'master HTTPS api'):
            log = (LOGS / ('page-' + service.split()[0] + '-api.log')).open('a')
            logs.append(log)
            processes.append(subprocess.Popen([sys.executable, str(ROOT / 'scripts/e2e/reuse.py'), str(UI), service], cwd=ROOT, stdout=log, stderr=subprocess.STDOUT, start_new_session=True))
        context = ssl.create_default_context(cafile=str(UI / 'test-only-browser-ca.pem'))
        deadline = time.monotonic() + 45
        while True:
            if any(p.poll() is not None for p in processes):
                raise RuntimeError('page service exited; inspect page API logs')
            try:
                with urllib.request.urlopen('https://localhost:7796/api/admin/v1/captcha', context=context, timeout=3) as response:
                    if response.status == 200:
                        break
            except OSError:
                pass
            if time.monotonic() >= deadline:
                raise RuntimeError('page service startup timed out')
            time.sleep(0.25)
        pointer.parent.mkdir(parents=True, exist_ok=True)
        # Exclusive creation also protects another local task's runtime pointer.
        fd = os.open(pointer, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(fd, 'wb') as file:
            info = os.fstat(file.fileno())
            pointer_receipt = (info.st_dev, info.st_ino)
            file.write((UI / 'runtime.json').read_bytes())
        print('READY: https://localhost:7796/admin/; Ctrl-C stops only these two fixture processes', flush=True)
        while all(p.poll() is None for p in processes):
            time.sleep(1)
    except KeyboardInterrupt:
        pass
    finally:
        # The terminal/supervisor may deliver both INT and TERM. Cleanup owns
        # child PIDs and must finish even if another stop signal arrives.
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
        if pointer_receipt is not None and pointer.exists():
            info = pointer.lstat()
            if (info.st_dev, info.st_ino) != pointer_receipt:
                raise RuntimeError('runtime pointer replaced by another task; retained')
            pointer.unlink()
        message = 'page fixture processes stopped; databases and private materials retained; exit codes=' + ','.join(str(p.returncode) for p in processes)
        with (LOGS / 'page-serve.log').open('a') as log:
            log.write(message + '\n')
        print(message, flush=True)


if __name__ == '__main__':
    try:
        if sys.argv[1:] == ['prepare']:
            prepare()
        elif sys.argv[1:] == ['build']:
            build_native()
        elif sys.argv[1:] == ['serve']:
            serve()
        else:
            raise RuntimeError('usage: m310_install_page_runtime.py prepare|build|serve')
    except (RuntimeError, OSError, subprocess.SubprocessError) as error:
        print('M3-10 page fixture: ' + str(error), file=sys.stderr)
        raise SystemExit(1)
