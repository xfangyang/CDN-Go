#!/usr/bin/env python3
"""Restart one retained local E2E service without recreating or reseeding its databases."""
import argparse
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import time
from urllib.parse import urlsplit


def refresh_config(raw, postgres_address, redis_address):
    """Retarget this fixture's DSN/queues; preserve credentials and unrelated listeners."""
    sources = []

    def source(match):
        parsed = urlsplit(json.loads(match[2]))
        if parsed.scheme not in ('postgres', 'postgresql') or parsed.hostname != '127.0.0.1':
            raise ValueError('Retained database must use the fixture loopback DSN')
        credentials = parsed.netloc.rsplit('@', 1)[0] + '@' if '@' in parsed.netloc else ''
        dsn = parsed._replace(netloc=credentials + postgres_address).geturl()
        sources.append(dsn)
        return match[1] + json.dumps(dsn)

    raw = re.sub(r'(?m)^([ \t]*source:[ \t]*)("(?:[^"\\]|\\.)*")[ \t]*$', source, raw)
    if len(sources) != 1:
        raise ValueError('Expected one retained PostgreSQL source')
    raw = re.sub(r'(?m)(^  redis:\n    addr: )["\'][^\n]*["\']',
                 lambda match: match[1] + json.dumps(redis_address), raw)
    raw = re.sub(r'(?m)^([ \t]*uri:[ \t]*")redis://127\.0\.0\.1:\d+(/[^"\n]*")',
                 lambda match: match[1] + 'redis://' + redis_address + match[2], raw)
    return raw, sources[0]


def mapped_address(name, port):
    address = subprocess.check_output(['docker', 'port', name, port + '/tcp'], text=True).strip()
    if not re.fullmatch(r'127\.0\.0\.1:[1-9][0-9]{0,4}', address) or int(address.rsplit(':', 1)[1]) > 65535:
        raise SystemExit('Retained database must be published only on loopback')
    return address


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('state', type=Path)
    parser.add_argument('service', help='Saved service name, e.g. "master HTTPS api"')
    args = parser.parse_args()
    directory = args.state.resolve(strict=True)
    manifest = directory / 'reuse.json'
    info = manifest.lstat()
    if not stat.S_ISREG(info.st_mode) or stat.S_IMODE(info.st_mode) != 0o600:
        raise SystemExit('reuse.json must be a regular 0600 file')
    state = json.loads(manifest.read_text())
    if state.get('schema') != 1 or args.service not in state.get('services', {}):
        raise SystemExit('Unknown retained service; inspect reuse.json for available names')
    service = state['services'][args.service]
    binary = Path(service['command']).resolve(strict=True)
    if binary.parent != directory / 'run' or binary.name not in ('cdn-master', 'cdn-license'):
        raise SystemExit('Retained executable must belong to this fixture directory')
    for name in state['containers']:
        label = subprocess.check_output(
            ['docker', 'inspect', '--format', '{{index .Config.Labels "cdn-go.e2e.run"}}', name],
            text=True,
        ).strip()
        if not name.startswith('cdn-go-e2e-' + state['runId'] + '-') or label != state['runId']:
            raise SystemExit('Container ownership does not match the retained fixture')
    for name in state['containers']:
        subprocess.run(['docker', 'start', name], stdout=subprocess.DEVNULL, check=True)
    for name in state['containers']:
        if name.endswith('-postgres'):
            probe = ['pg_isready', '-U', 'e2e', '-d', 'cdn_go_e2e']
        elif name.endswith('-redis'):
            probe = ['redis-cli', 'ping']
        else:
            raise SystemExit('Unsupported retained database container')
        deadline = time.monotonic() + 30
        while True:
            try:
                ready = subprocess.run(
                    ['docker', 'exec', name, *probe], capture_output=True, text=True, timeout=5,
                )
                if ready.returncode == 0 and (probe[0] != 'redis-cli' or ready.stdout.strip() == 'PONG'):
                    break
            except subprocess.TimeoutExpired:
                pass
            if time.monotonic() >= deadline:
                raise SystemExit('Retained database did not become ready: ' + name)
            time.sleep(0.25)
    # Never let an unrelated shell's database or key settings redirect this local fixture.
    env = {key: value for key, value in os.environ.items()
           if not key.startswith(('CDN_', 'GOWIND_', 'AUDIT_'))}
    env.update(service['environment'])
    postgres = next(name for name in state['containers'] if name.endswith('-postgres'))
    redis = next(name for name in state['containers'] if name.endswith('-redis'))
    postgres_address, redis_address = mapped_address(postgres, '5432'), mapped_address(redis, '6379')
    command_args = list(service['args'])
    config_index = command_args.index('--conf') + 1
    original = Path(command_args[config_index]).resolve(strict=True)
    if not original.is_relative_to(directory):
        raise SystemExit('Retained configuration must belong to this fixture directory')
    raw, dsn = refresh_config((original / 'fixture.yaml').read_text(), postgres_address, redis_address)
    current = directory / 'reuse-configs' / re.sub(r'[^a-z0-9]+', '-', args.service.lower())
    current.mkdir(mode=0o700, parents=True, exist_ok=True)
    config = current / 'fixture.yaml'
    config.write_text(raw)
    config.chmod(0o600)
    command_args[config_index] = str(current)
    prefix = 'CDN_MASTER' if binary.name == 'cdn-master' else 'CDN_LICENSE'
    env[prefix + '_DATABASE_DSN'] = dsn
    env[prefix + '_REDIS_ADDR'] = redis_address
    env[prefix + '_TASK_REDIS_URI'] = 'redis://' + redis_address + ('/1' if binary.name == 'cdn-master' else '/2')
    os.chdir(service['directory'])
    os.execve(binary, [str(binary), *command_args], env)


if __name__ == '__main__':
    main()
