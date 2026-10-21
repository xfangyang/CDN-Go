#!/usr/bin/env python3
"""M0-12: fail on unreviewed input drift; never repair or update a lock."""
import hashlib
import json
import re
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


def require(condition, message):
    if not condition:
        raise ValueError(message)


def verify_files(root, entries):
    for name, expected in entries.items():
        path = root / name
        require(path.is_file(), f"locked input missing: {name}")
        require(hashlib.sha256(path.read_bytes()).hexdigest() == expected,
                f"locked input changed: {name}; review and update M0-12 inventory")


def verify_images(images):
    for name, item in images.items():
        require(re.fullmatch(r"sha256:[0-9a-f]{64}", item['index']), f"unlocked image: {name}")
        require(set(item['platforms']) == {'amd64', 'arm64'}, f"image platforms missing: {name}")
        for digest in item['platforms'].values():
            require(re.fullmatch(r"sha256:[0-9a-f]{64}", digest), f"unlocked platform: {name}")
        require('latest' not in item['tag'], f"floating image tag: {name}")


def verify_fixture_images(text, images, label):
    for image in re.findall(r'(?:postgres|redis):[0-9][^\s"\')]+', text):
        name = image.split(':', 1)[0]
        require(image == images['library/' + name]['reference'], f'unreviewed fixture image in {label}: {image}')


def output(*args):
    return subprocess.check_output(args, cwd=ROOT, text=True).strip()


def verify_environment(toolchain):
    require(sys.version_info >= tuple(map(int, toolchain['python_minimum'].split('.'))),
            'host Python 3.10+ is required')
    for name, args, expected in [
        ('Go', ('go', 'env', 'GOVERSION'), 'go' + toolchain['go']),
        ('Node', ('node', '--version'), 'v' + toolchain['node']),
        ('pnpm', ('pnpm', '--version'), toolchain['pnpm']),
        ('protoc', ('protoc', '--version'), 'libprotoc ' + toolchain['protoc']),
        ('Buf', ('buf', '--version'), toolchain['buf']),
    ]:
        actual = output(*args)
        require(actual == expected, f'{name}: expected {expected}, got {actual}')
    require(output('golangci-lint', 'version').startswith(
        'golangci-lint has version ' + toolchain['golangci_lint'] + ' '), 'golangci-lint version mismatch')
    print('Host Go/Node/pnpm/protoc/Buf/golangci-lint versions and Python minimum: PASS')


def verify_installed_generators(root):
    inventory = json.loads((root / 'docs/versions/generators.json').read_text())
    for item in inventory['generators']:
        info = output('go', 'version', '-m', str(root / 'bin' / item['name']))
        require('\tpath\t' + item['package'] + '\n' in info, f"generator package mismatch: {item['name']}")
        module = item['module']
        if module['version'] != '(devel)':
            require('\tmod\t' + module['path'] + '\t' + module['version'] + '\t' in info,
                    f"generator version mismatch: {item['name']}")
        # Local copied-source TS binaries are additionally source/stamp checked by make tools.
    print('Installed generator package/version identities: PASS')


def verify_references(root, manifest):
    toolchain = manifest['toolchain']
    go_mod = (root / 'backend/go.mod').read_text()
    require(re.search(r'^go ' + re.escape(toolchain['go']) + r'$', go_mod, re.M), 'go.mod Go drift')
    agent = json.loads(output('go', '-C', str(root / 'agent'), 'mod', 'edit', '-json'))
    verify_agent_module(agent, toolchain['go'])
    package = json.loads((root / 'frontend/admin/vue-vben/package.json').read_text())
    require(package['packageManager'] == 'pnpm@' + toolchain['pnpm'], 'pnpm packageManager drift')
    workflow = (root / '.github/workflows/check.yml').read_text()
    for action in re.findall(r'uses:\s+(\S+)', workflow):
        require(re.fullmatch(r'[^@]+@[0-9a-f]{40}', action), f'CI action not pinned: {action}')
    for dockerfile in [root / 'backend/Dockerfile', root / 'edge/build/Dockerfile']:
        for image in re.findall(r'^FROM\s+(\S+)', dockerfile.read_text(), re.M):
            require('@sha256:' in image, f'Docker base is not pinned: {image}')
    images = json.loads((root / 'deploy/dev/images.lock.json').read_text())['images']
    verify_images(images)
    compose = (root / 'deploy/dev/compose.yaml').read_text()
    for image in ['postgres', 'redis']:
        require(images['library/' + image]['reference'] in compose, f'{image} Compose drift')
    # All actual database fixtures must retain a digest; version ranges are not locks.
    files = list((root / 'backend').rglob('*.go')) + list((root / 'agent').rglob('*.go')) + list((root / 'scripts').glob('*.sh'))
    for path in files:
        verify_fixture_images(path.read_text(), images, path.relative_to(root))
    decision = (root / 'docs/decisions/0002-versions.md').read_text()
    require('docs/versions.lock.json' in decision and 'openssl-clienthello-raw.patch' in decision,
            'version decision missing lock or patch upgrade reference')


def verify_agent_module(module, go_version):
    """M3-02: the sole source replacement is the reviewed sibling backend module."""
    require(module['Module']['Path'] == 'cdn-go/agent' and module['Go'] == go_version,
            'Agent module or Go version drift')
    replacements = module.get('Replace') or []
    require(len(replacements) == 1 and replacements[0]['Old'] == {'Path': 'cdn-go'}
            and replacements[0]['New'] == {'Path': '../backend'},
            'Agent must only replace cdn-go with ../backend')
    selected = {item['Path']: item['Version'] for item in module.get('Require', [])}
    require(selected.get('cdn-go') == 'v0.0.0', 'Agent workspace module identity drift')
    for name, version in selected.items():
        require(re.fullmatch(r'v[0-9]+\.[0-9]+\.[0-9]+(?:[-+][0-9A-Za-z.+-]+)?', version),
                f'unpinned Agent module: {name}')


def main():
    manifest = json.loads((ROOT / 'docs/versions.lock.json').read_text())
    require(manifest['schema'] == 1, 'unsupported version inventory schema')
    verify_files(ROOT, manifest['locked_files'])
    verify_references(ROOT, manifest)
    dockerfiles = output('git', 'ls-files', '--cached', '--others', '--exclude-standard', '*Dockerfile*').splitlines()
    actual = {name for name in dockerfiles if (ROOT / name).is_file()}
    require(actual == {'backend/Dockerfile', 'edge/build/Dockerfile'}, 'unreviewed Dockerfile added')
    verify_environment(manifest['toolchain'])
    verify_installed_generators(ROOT)
    browser = manifest['playwright']
    path = ('frontend/admin/vue-vben/node_modules/.pnpm/playwright-core@' + browser['version'] +
            '/node_modules/playwright-core/browsers.json')
    verify_files(ROOT, {path: browser['browsers_json_sha256']})
    print(f"M0-12: {len(manifest['locked_files'])} locked inputs/inventories consistent; no network or lock mutation.")


if __name__ == '__main__':
    try:
        main()
    except (ValueError, OSError, subprocess.CalledProcessError) as error:
        sys.exit('Version verification failed: ' + str(error))
