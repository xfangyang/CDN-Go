#!/usr/bin/env python3
"""M3-10 local native Filebeat/ES proof; never substitutes for systemd VMs."""
import base64
import hashlib
import tarfile
import json
import os
from pathlib import Path
import shutil
import ssl
import subprocess
import sys
import time
import urllib.error
import urllib.request
import uuid

ROOT = Path(__file__).resolve().parents[2]
REVIEW = ROOT / 'frontend/admin/vue-vben/.cache/review'
CANDIDATE = REVIEW / 'M3-10-filebeat-candidate'
FINAL = REVIEW / 'M3-10-filebeat-final'
LOGS = ROOT / 'dist/validation/M3-10'


def main():
    LOGS.mkdir(parents=True, exist_ok=True)
    if FINAL.exists() or CANDIDATE.exists():
        raise RuntimeError('existing M3-10 dataset: inspect/reuse it before running again')
    state = json.loads((REVIEW / 'M3-07-final/es/private.json').read_text())
    port = subprocess.check_output(['docker', 'port', state['container'], '9200/tcp'], text=True).strip().rsplit(':', 1)[1]
    url = 'https://127.0.0.1:' + port
    context = ssl.create_default_context(cafile=state['ca_file'])
    authorization = 'Basic ' + base64.b64encode((state['username'] + ':' + state['master_password']).encode()).decode()

    def request(method, path, body=None):
        raw = None if body is None else json.dumps(body).encode()
        req = urllib.request.Request(url + path, data=raw, method=method, headers={'Authorization': authorization, 'Content-Type': 'application/json'})
        try:
            with urllib.request.urlopen(req, context=context, timeout=10) as response:
                return response.status, json.load(response)
        except urllib.error.HTTPError as error:
            return error.code, None

    deadline = time.monotonic() + 50
    while True:
        try:
            status, _ = request('GET', '/')
            if status == 200:
                break
        except OSError:
            pass
        if time.monotonic() >= deadline:
            raise RuntimeError('ES unavailable')
        time.sleep(1)
    for stream in ('cdn-access', 'cdn-stream-access', 'cdn-waf'):
        if request('GET', '/_data_stream/' + stream)[0] != 200:
            raise RuntimeError('pre-created stream missing: ' + stream)
    CANDIDATE.mkdir(mode=0o700)
    keys = []
    container = None
    passed = False
    secrets = [state['master_password']]
    try:
        role = {'cluster': ['monitor'], 'indices': [{'names': ['cdn-access', 'cdn-stream-access', 'cdn-waf'], 'privileges': ['create_doc']}]}
        for _ in range(2):
            status, key = request('POST', '/_security/api_key', {'name': 'cdn-go-node-9310001-' + str(uuid.uuid4()), 'role_descriptors': {'cdn_node': role}})
            if status != 200:
                raise RuntimeError('node key creation failed: ' + str(status))
            keys.append({'ID': key['id'], 'Secret': key['api_key']})
            secrets.extend([key['api_key'], key['id'], key.get('encoded', '')])
        control = {'URL': 'https://es:9200', 'Username': state['username'], 'Password': state['master_password'], 'Keys': keys}
        (CANDIDATE / 'control.json').write_text(json.dumps(control)); (CANDIDATE / 'control.json').chmod(0o600)
        shutil.copyfile(state['ca_file'], CANDIDATE / 'ca.pem'); (CANDIDATE / 'ca.pem').chmod(0o600)
        env = os.environ.copy(); env.update(CGO_ENABLED='0', GOOS='linux', GOARCH='amd64')
        command = ['go', 'test', '-tags=integration,node_install_integration', '-c', '-o', str(CANDIDATE / 'filebeat-test'), './internal/filebeat/integration']
        with (LOGS / 'filebeat-build.log').open('w') as log:
            if subprocess.run(command, cwd=ROOT / 'agent', env=env, stdout=log, stderr=subprocess.STDOUT).returncode:
                raise RuntimeError('native Filebeat test build failed; see filebeat-build.log')
        # Reuse the previously downloaded fixed native artifact, avoiding a
        # registry pull. Its vendor SHA-512 and actual binary version are checked.
        archive = ROOT / 'dist/node-cache/filebeat-9.5.4-linux-x86_64.tar.gz'
        expected = Path(str(archive) + '.sha512').read_text().split()[0]
        digest = hashlib.sha512(archive.read_bytes()).hexdigest()
        if digest != expected:
            raise RuntimeError('cached native Filebeat vendor digest mismatch')
        with tarfile.open(archive, 'r:gz') as package:
            member = package.getmember('filebeat-9.5.4-linux-x86_64/filebeat')
            if not member.isfile() or member.size > 512 << 20:
                raise RuntimeError('native Filebeat archive member invalid')
            with package.extractfile(member) as source, (CANDIDATE / 'source-filebeat').open('wb') as target:
                shutil.copyfileobj(source, target)
        (CANDIDATE / 'source-filebeat').chmod(0o700)
        lock = json.loads((ROOT / 'edge/images.lock.json').read_text())
        image = next(row['image'] for row in lock['runtime_matrix'] if row['name'] == 'ubuntu:24.04')
        network = 'cdn-go-m306-es_default'
        args = ['docker', 'create', '--platform', 'linux/amd64', '--user', '0:0', '--network', network, '-e', 'CDN_M310_NATIVE_FIXTURE=1', '-v', str(CANDIDATE) + ':/fixture', '--entrypoint', '/fixture/filebeat-test', image, '-test.v', '-test.run', '^TestM310NativeFilebeatTLSStreamsAndRotation$']
        container = subprocess.check_output(args, text=True, stderr=subprocess.DEVNULL, timeout=180).strip()
        result = subprocess.run(['docker', 'start', '-a', container], stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, timeout=240)
        output = result.stdout
        if (CANDIDATE / 'filebeat.log').exists():
            output += '\n' + (CANDIDATE / 'filebeat.log').read_text()
        for secret in sorted(filter(None, secrets), key=len, reverse=True):
            output = output.replace(secret, '[REDACTED]')
        (LOGS / 'filebeat-native.log').write_text(output)
        if result.returncode or not (CANDIDATE / 'SUCCESS').exists():
            raise RuntimeError('native Filebeat proof failed; see filebeat-native.log')
        # Runtime output is diagnostic, not reusable data; only sanitized logs persist.
        (CANDIDATE / 'filebeat.log').unlink(missing_ok=True)
        (CANDIDATE / 'metadata.json').write_text(json.dumps({'node_id': 9310001, 'streams': ['cdn-access', 'cdn-stream-access', 'cdn-waf'], 'es_url': url, 'es_container': state['container'], 'runtime_image': image, 'filebeat_archive_sha512': digest, 'network': network, 'evidence': 'local actual Filebeat process; systemd VM validation not run'}, indent=2))
        CANDIDATE.rename(FINAL)
        passed = True
        print('PASS: native Filebeat TLS/three streams/headers/least privilege/rotation/registry/key reuse; final dataset retained')
    finally:
        if container:
            subprocess.run(['docker', 'rm', '-f', container], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, check=False)
        if not passed:
            if keys:
                request('DELETE', '/_security/api_key', {'ids': [key['ID'] for key in keys], 'owner': True})
            # Delete only this failed fixture's namespace, preserving historical datasets.
            for stream in ('cdn-access', 'cdn-stream-access', 'cdn-waf'):
                request('POST', '/' + stream + '/_delete_by_query?conflicts=proceed&refresh=true', {'query': {'bool': {'filter': [{'term': {'node_id': 9310001}}, {'prefix': {'request_id': 'TEST_ONLY_M310_'}}]}}})
            shutil.rmtree(CANDIDATE)


def reuse():
    """Read the retained registry and prove a restart does not replay old rows."""
    if not (FINAL / 'SUCCESS').exists():
        raise RuntimeError('final passed Filebeat dataset required')
    control = json.loads((FINAL / 'control.json').read_text())
    metadata = json.loads((FINAL / 'metadata.json').read_text())
    port = subprocess.check_output(['docker', 'port', metadata['es_container'], '9200/tcp'], text=True).strip().rsplit(':', 1)[1]
    authorization = 'Basic ' + base64.b64encode((control['Username'] + ':' + control['Password']).encode()).decode()
    context = ssl.create_default_context(cafile=str(FINAL / 'ca.pem'))

    def rows():
        result = {}
        for stream in metadata['streams']:
            body = json.dumps({'size': 20, 'query': {'term': {'node_id': metadata['node_id']}}}).encode()
            req = urllib.request.Request('https://127.0.0.1:' + port + '/' + stream + '/_search', data=body,
                                         headers={'Authorization': authorization, 'Content-Type': 'application/json'})
            with urllib.request.urlopen(req, context=context, timeout=10) as response:
                value = json.load(response)
            result[stream] = sorted(row['_source']['request_id'] for row in value['hits']['hits'])
        return result

    before = rows()
    expected = {'cdn-access': ['TEST_ONLY_M310_access_' + str(i) for i in (1, 4, 5, 6)],
                'cdn-stream-access': ['TEST_ONLY_M310_stream_2'], 'cdn-waf': ['TEST_ONLY_M310_waf_3']}
    if before != {key: sorted(value) for key, value in expected.items()}:
        raise RuntimeError('final Filebeat rows are incomplete or duplicated')
    root = '/fixture/final/filebeat'
    container = subprocess.check_output(['docker', 'create', '--platform', 'linux/amd64', '--user', '0:0',
        '--network', metadata['network'], '-v', str(FINAL) + ':/fixture', '--entrypoint', root + '/bin/filebeat',
        metadata['runtime_image'], '-e', '--path.home', root, '--path.config', root + '/conf',
        '--path.data', root + '/data', '--path.logs', root + '/logs', '-c', root + '/conf/filebeat.yml'], text=True).strip()
    try:
        subprocess.run(['docker', 'start', container], stdout=subprocess.DEVNULL, check=True)
        time.sleep(12)  # bounded native scan interval; no systemd claim
        subprocess.run(['docker', 'stop', '--time', '10', container], stdout=subprocess.DEVNULL, check=True)
        output = subprocess.check_output(['docker', 'logs', container], stderr=subprocess.STDOUT, text=True)
        for secret in [control['Password'], *[row[key] for row in control['Keys'] for key in ('ID', 'Secret')]]:
            output = output.replace(secret, '[REDACTED]')
        (LOGS / 'filebeat-reuse.log').write_text(output)
        code = subprocess.check_output(['docker', 'inspect', '--format', '{{.State.ExitCode}}', container], text=True).strip()
        if code != '0' or rows() != before:
            raise RuntimeError('retained registry replay or process failure')
        print('PASS: original Filebeat registry/key/log paths reused; six exact request IDs unchanged')
    finally:
        subprocess.run(['docker', 'rm', '-f', container], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, check=False)


if __name__ == '__main__':
    try:
        if sys.argv[1:] == ['--reuse']:
            reuse()
        elif not sys.argv[1:]:
            main()
        else:
            raise RuntimeError('usage: m310_filebeat_runtime.py [--reuse]')
    except (RuntimeError, OSError, subprocess.SubprocessError) as error:
        print('M3-10 local Filebeat: ' + str(error), file=sys.stderr)
        raise SystemExit(1)
