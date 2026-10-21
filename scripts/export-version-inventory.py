#!/usr/bin/env python3
"""M0-12/M3-02: export candidate inventories offline; never overwrite reviewed locks.

Run from any directory with the pinned tools on PATH:
    python3 scripts/export-version-inventory.py --output /absolute/new-directory
This reads the local module cache and installed workspace. It never installs,
downloads or updates a dependency. Review candidate files before copying them.
"""
import argparse
import hashlib
import json
import os
import pathlib
import re
import subprocess
import sys
import tempfile

ROOT = pathlib.Path(__file__).resolve().parents[1]
GENERATOR_NAMES = (
    "gow", "buf", "ent", "protoc-gen-go", "protoc-gen-go-grpc",
    "protoc-gen-go-http", "protoc-gen-go-errors", "protoc-gen-validate",
    "protoc-gen-go-redact", "protoc-gen-openapi", "protoc-gen-typescript-http",
    "protoc-gen-typescript-http-json",
)


def run(*command, workspace="off"):
    """Read local metadata only; unavailable module data must fail offline."""
    env = dict(os.environ, GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local", GOFLAGS="-mod=readonly", GOWORK=workspace)
    result = subprocess.run(command, cwd=ROOT, env=env, text=True, capture_output=True, check=False)
    if result.returncode:
        raise ValueError(f"Command failed ({result.returncode}): {' '.join(command)}\n{result.stderr.strip()}")
    return result.stdout


def read_json(path):
    return json.loads(path.read_text())


def target_directory(value):
    path = pathlib.Path(value).absolute()
    if path.is_symlink() or (path.exists() and (not path.is_dir() or any(path.iterdir()))):
        raise argparse.ArgumentTypeError("--output must be a new or empty real directory; existing inventories are never overwritten")
    return path


def installed_metadata(tree):
    result = {}

    def visit(item):
        if isinstance(item, dict):
            if "version" in item and "path" in item and "from" in item and not item["version"].startswith("link:"):
                path = pathlib.Path(item["path"]) / "package.json"
                if path.is_file():
                    manifest = read_json(path)
                    result[manifest["name"] + "@" + manifest["version"]] = {
                        "license": manifest.get("license"),
                        "repository": manifest.get("repository"),
                    }
            for value in item.values():
                visit(value)
        elif isinstance(item, list):
            for value in item:
                visit(value)

    visit(tree)
    return result


def export(out, temporary):
    global OUT, RAW, PARSED, INSTALLED, GENERATORS, MODCACHE, GO_VERSION, NODE_VERSION, PNPM_VERSION, HOST
    OUT = out
    inputs = [ROOT / path for path in (
        "backend/go.mod", "backend/go.sum", "agent/go.mod", "agent/go.sum", "scripts/install-generation-tools.sh",
        "frontend/admin/vue-vben/package.json", "frontend/admin/vue-vben/pnpm-lock.yaml",
        "frontend/admin/vue-vben/pnpm-workspace.yaml",
    )]
    before = {path: sha(path) for path in inputs}
    GO_VERSION = run("go", "env", "GOVERSION").strip()
    NODE_VERSION = run("node", "--version").strip().removeprefix("v")
    PNPM_VERSION = run("pnpm", "--version").strip()
    HOST = "/".join(run("go", "env", "GOHOSTOS", "GOHOSTARCH").split())
    MODCACHE = pathlib.Path(run("go", "env", "GOMODCACHE").strip())
    RAW = temporary / "go-modules.json"
    RAW.write_text(run("go", "-C", "backend", "list", "-m", "-json", "all"))
    verified = run("go", "-C", "backend", "mod", "verify").strip()
    if verified != "all modules verified":
        raise ValueError(f"Unexpected go mod verify result: {verified}")
    frontend_raw = run("pnpm", "--dir", "frontend/admin/vue-vben", "list", "-r", "--depth", "Infinity", "--json")
    frontend_tree = json.loads(frontend_raw)
    INSTALLED = installed_metadata(frontend_tree)
    # Parse the existing lock using its already-installed exact YAML package.
    # Never install a parser or accept a different parser version implicitly.
    PARSED = json.loads(run("node", "-e", """
const fs = require('node:fs');
const parser = './frontend/admin/vue-vben/node_modules/.pnpm/yaml@2.6.1/node_modules/yaml';
if (require(parser + '/package.json').version !== '2.6.1') throw new Error('Expected installed yaml 2.6.1');
process.stdout.write(JSON.stringify(require(parser).parse(fs.readFileSync('frontend/admin/vue-vben/pnpm-lock.yaml', 'utf8'))));
"""))
    GENERATORS = temporary / "generators.txt"
    GENERATORS.write_text(run("go", "version", "-m", *("bin/" + name for name in GENERATOR_NAMES)))
    generate()
    generate_agent()
    if {path: sha(path) for path in inputs} != before:
        raise ValueError("Inventory input changed during export; no candidate is published")


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def generate_agent():
    raw = run('go', '-C', 'agent', 'list', '-m', '-json', 'all')
    decoder = json.JSONDecoder()
    records = []
    while raw.strip():
        value, end = decoder.raw_decode(raw.lstrip())
        raw = raw.lstrip()[end:]
        record = {'path': value['Path'], 'version': value.get('Version'),
                  'direct': not value.get('Indirect', False)}
        if value.get('Main'):
            record.update({'state': 'workspace', 'directory': 'agent', 'source': 'repository'})
        elif value.get('Replace'):
            replacement = value['Replace']
            if value['Path'] != 'cdn-go' or replacement['Path'] != '../backend' or replacement.get('Version'):
                raise ValueError('Unreviewed Agent module replacement')
            record.update({'state': 'workspace-replace', 'directory': 'backend',
                           'source': 'repository', 'replace': '../backend'})
        else:
            record.update({'state': 'module-zip-verified' if value.get('Sum') else 'selected-module-graph-only',
                           'sum': value.get('Sum'), 'go_mod_sum': value.get('GoModSum'),
                           'source': 'https://pkg.go.dev/' + value['Path'] + '@' + value['Version']})
            if value.get('Dir'):
                evidence = []
                for path in sorted(pathlib.Path(value['Dir']).iterdir()):
                    if path.is_file() and re.fullmatch(r'(LICENSE|LICENCE|COPYING|NOTICE)([.-].*)?', path.name, re.I):
                        evidence.append({'file': path.name, 'sha256': sha(path)})
                if evidence:
                    record['license_files'] = evidence
        if value.get('GoVersion'):
            record['go_version'] = value['GoVersion']
        records.append(record)
    # Go 1.26.4's mod verify treats the local, non-domain cdn-go replacement as
    # an archive and rejects its missing ziphash. Mark both repository modules
    # as source roots only for verification; graph export/builds retain GOWORK=off.
    with tempfile.TemporaryDirectory(prefix='cdn-go-agent-verify-') as directory:
        work = pathlib.Path(directory) / 'go.work'
        work.write_text('go ' + GO_VERSION.removeprefix('go') + '\n\nuse (\n' +
                        ''.join('  ' + json.dumps(str(ROOT / name)) + '\n' for name in ['agent', 'backend']) + ')\n')
        verified = run('go', '-C', 'agent', 'mod', 'verify', workspace=str(work)).strip()
    if verified != 'all modules verified':
        raise ValueError('Agent module verification failed')
    write('agent-go-modules.json', {
        'schema': 1, 'task': 'M3-02', 'toolchain': GO_VERSION,
        'command': 'go -C agent list -m -json all',
        'verification_command': 'GOWORK=<temporary workspace using agent and backend> go -C agent mod verify', 'verification_result': verified,
        'inputs': {name: sha(ROOT / name) for name in ['agent/go.mod', 'agent/go.sum', 'backend/go.mod', 'backend/go.sum']},
        'notes': ['The sole local replacement cdn-go => ../backend is repository source, not a floating network module.',
                  'Existing pinned GoWind/Protobuf runtime and gopsutil/YAML/UUID versions are reused; no new large runtime dependency.',
                  'Only cache verification uses a temporary workspace; local repository source is controlled by Git, never assigned a fabricated archive checksum.',
                  'License files are observed hashes; graph-only dependencies do not imply linked or verified archives.'],
        'module_count_including_workspace': len(records),
    }, 'modules', records)


def export_agent(out):
    """Export the new module without requiring unchanged frontend/generator cache archives."""
    global OUT, GO_VERSION
    OUT = out
    GO_VERSION = run('go', 'env', 'GOVERSION').strip()
    paths = [ROOT / name for name in ['agent/go.mod', 'agent/go.sum', 'backend/go.mod', 'backend/go.sum']]
    before = {path: sha(path) for path in paths}
    generate_agent()
    if {path: sha(path) for path in paths} != before:
        raise ValueError('Agent inventory input changed during export')


def relative(path):
    return path.relative_to(ROOT).as_posix()


def write(name, metadata, key, records):
    # A record per line keeps reviews compact without committing the large tree.
    text = json.dumps(metadata, ensure_ascii=False, indent=2)
    text = text[:-2] + ',\n  ' + json.dumps(key) + ': [\n'
    text += ',\n'.join('    ' + json.dumps(x, ensure_ascii=False, separators=(',', ':')) for x in records)
    text += '\n  ]\n}\n'
    json.loads(text)
    (OUT / name).write_text(text)


def generator_pins():
    installer = (ROOT / 'scripts/install-generation-tools.sh').read_text()
    block = re.search(r"done <<'TOOLS'\n(.*?)\nTOOLS", installer, re.S)
    if not block:
        raise ValueError('Cannot identify the generator installer version block')
    pins = {}
    for entry in block.group(1).splitlines():
        package, version = entry.rsplit('@', 1)
        name = package.rsplit('/', 1)[-1]
        if re.fullmatch(r'v[0-9]+', name):
            name = package.rsplit('/', 2)[-2]
        if name in pins:
            raise ValueError(f'Duplicate generator name: {name}')
        pins[name] = (package, version)
    if set(pins) != set(GENERATOR_NAMES[:-2]):
        raise ValueError('Generator list changed; review and update the exporter before exporting')
    match = re.search(r'^typescript_version=(\S+)$', installer, re.M)
    if not match:
        raise ValueError('Cannot identify the TypeScript generator source version')
    return pins, match.group(1)


def check_stamp(name, version):
    binary = ROOT / 'bin' / name
    stamp = binary.with_name(name + '.install-stamp').read_text().strip()
    if stamp != version + ' ' + sha(binary):
        raise ValueError(f'Generator source version or binary checksum mismatch: {name}')


def generate():
    raw = RAW.read_text()
    decoder = json.JSONDecoder()
    modules = []
    while raw.strip():
        raw = raw.lstrip()
        item, end = decoder.raw_decode(raw)
        modules.append(item)
        raw = raw[end:]

    go_records = []
    for item in modules:
        record = {'path': item['Path'], 'version': item.get('Version'), 'direct': not item.get('Indirect', False)}
        if item.get('Main'):
            record.update({'state': 'workspace', 'directory': 'backend', 'go_version': item['GoVersion'], 'source': 'repository', 'replace': None})
        else:
            record.update({'state': 'module-zip-verified' if item.get('Sum') else 'selected-module-graph-only',
                           'sum': item.get('Sum'), 'go_mod_sum': item.get('GoModSum'),
                           'source': 'https://pkg.go.dev/' + item['Path'] + '@' + item['Version'],
                           'replace': item.get('Replace')})
            if item.get('GoVersion'):
                record['go_version'] = item['GoVersion']
            if item.get('Dir'):
                directory = pathlib.Path(item['Dir'])
                evidence = []
                for path in sorted(directory.iterdir()):
                    if path.is_file() and re.fullmatch(r'(LICENSE|LICENCE|COPYING|NOTICE)([.-].*)?', path.name, re.I):
                        evidence.append({'file': path.name, 'sha256': sha(path)})
                if evidence:
                    record['license_files'] = evidence
        go_records.append(record)

    write('go-modules.json', {
        'schema': 1,
        'task': 'M0-12',
        'command': 'go -C backend list -m -json all',
        'verification_command': 'go -C backend mod verify',
        'verification_result': 'all modules verified',
        'toolchain': GO_VERSION,
        'inputs': {path: sha(ROOT / path) for path in ['backend/go.mod', 'backend/go.sum']},
        'module_count_including_workspace': len(modules),
        'direct_dependency_count': sum(not x.get('Main') and not x.get('Indirect') for x in modules),
        'graph_only_count': sum(not x.get('Main') and not x.get('Sum') for x in modules),
        'notes': [
            'Every selected module from go list is listed, including graph-only modules not used by the compiled packages.',
            'A null sum means the current build has not downloaded that module archive; it is not claimed as linked or verified.',
            'go_mod_sum is also null when lazy module loading did not need that module file. Parent go.mod/go.sum hashes preserve the selecting graph.',
            'license_files contain hashes of observed module-root notices. No license is inferred for graph-only entries.',
            'No replace directives are active. Workspace source is governed by the repository commit.'
        ],
    }, 'modules', go_records)

    frontend = ROOT / 'frontend/admin/vue-vben'
    lock = PARSED
    installed = INSTALLED
    workspaces = []
    for path, importer in sorted(lock['importers'].items()):
        manifest_path = frontend / path / 'package.json'
        manifest = json.loads(manifest_path.read_text())
        workspaces.append({'directory': path, 'name': manifest['name'], 'version': manifest.get('version'),
                           'state': 'workspace', 'private': manifest.get('private', False),
                           'license': manifest.get('license'), 'package_json_sha256': sha(manifest_path),
                           **importer})
    frontend_records = []
    for key, item in sorted(lock['packages'].items()):
        name, version = key.rsplit('@', 1)
        resolution = item['resolution']
        # All existing resolutions are registry integrity pins (no git/file/tarball).
        if set(resolution) != {'integrity'}:
            raise ValueError(f'Inspect non-registry resolution before exporting: {key}: {resolution}')
        basename = name.split('/')[-1]
        record = {'name': name, 'version': version, 'integrity': resolution['integrity'],
                  'source': f'https://registry.npmjs.org/{name}/-/{basename}-{version}.tgz',
                  'state': 'installed-on-validation-host' if key in installed else 'locked-not-installed-on-validation-host'}
        if key in installed:
            record['license'] = installed[key]['license']
            if installed[key].get('repository'):
                record['repository'] = installed[key]['repository']
        for field in ('os', 'cpu', 'libc', 'engines', 'hasBin', 'deprecated', 'peerDependencies', 'peerDependenciesMeta'):
            if field in item:
                record[field] = item[field]
        frontend_records.append(record)
    write('frontend-packages.json', {
        'schema': 1,
        'task': 'M0-12',
        'command': 'pnpm --dir frontend/admin/vue-vben list -r --depth Infinity --json',
        'normalization': 'All exact package identities, integrity and platform constraints from pnpm-lock.yaml; installed state/license from the command tree and package.json.',
        'node_version': NODE_VERSION, 'pnpm_version': PNPM_VERSION, 'validation_host': HOST,
        'lockfile_version': lock['lockfileVersion'],
        'inputs': {relative(frontend / name): sha(frontend / name) for name in ['package.json', 'pnpm-lock.yaml', 'pnpm-workspace.yaml']},
        'counts': {'workspaces': len(workspaces), 'locked_packages': len(frontend_records), 'peer_resolved_snapshots': len(lock['snapshots']), 'installed_unique_packages': len(installed)},
        'notes': ['All optional platform packages are retained even when unavailable on this host.',
                  'The original pnpm lock remains authoritative for full transitive and peer edges; its SHA256 is recorded.',
                  'Workspace links stay workspace links, not published registry versions.',
                  'License values reproduce installed package.json declarations, not an independently inferred license conclusion.',
                  'A missing license value or a locked-only entry requires consulting the pinned package archive notice before redistribution.'],
        'settings': lock['settings'], 'catalogs': lock['catalogs'], 'workspaces': workspaces,
    }, 'packages', frontend_records)

    generator_records = []
    current = None
    last_module = None
    for line in GENERATORS.read_text().splitlines():
        if not line.startswith('\t'):
            path, compiler = line.split(': ', 1)
            current = {'name': pathlib.Path(path).name, 'observed_compiler': compiler, 'dependencies': []}
            generator_records.append(current)
            continue
        parts = line.strip().split('\t')
        if parts[0] == 'path':
            current['package'] = parts[1]
        elif parts[0] in ('mod', 'dep'):
            module = {'path': parts[1], 'version': parts[2], 'sum': parts[3] if len(parts) > 3 else None}
            if parts[0] == 'mod':
                current['module'] = module
            else:
                current['dependencies'].append(module)
            last_module = module
        elif parts[0] == '=>':
            last_module['replace'] = {'path': parts[1], 'version': parts[2], 'sum': parts[3] if len(parts) > 3 else None}

    pins, typescript_version = generator_pins()
    if tuple(item['name'] for item in generator_records) != GENERATOR_NAMES:
        raise ValueError('Missing or unknown generator build information')
    for item in generator_records:
        if item['name'] in pins:
            package, version = pins[item['name']]
            if item['package'] != package or item['module']['version'] != version:
                raise ValueError(f"Generator does not match installer pin: {item['name']}")
            if any('replace' in module for module in [item['module'], *item['dependencies']]):
                raise ValueError(f"Unexpected replacement in pinned generator: {item['name']}")
        if item['name'] == 'protoc-gen-typescript-http':
            check_stamp(item['name'], typescript_version)
            item['source_version'] = typescript_version
            item['source_modules'] = []
            for name in ['protoc-gen-typescript-http', 'protoc-gen-common']:
                path = f'github.com/tx7do/go-wind-toolkit/{name}'
                cache = (MODCACHE / 'cache/download') / path / '@v'
                item['source_modules'].append({'path': path, 'version': typescript_version,
                                               'sum': (cache / (typescript_version + '.ziphash')).read_text().strip(),
                                               'go_mod_sha256': sha(cache / (typescript_version + '.mod'))})
            item['note'] = 'Installer copies both exact modules preserving the upstream sibling replace; local build info therefore reports (devel).'
        if item['name'] == 'protoc-gen-typescript-http-json':
            item['source_version'] = 'repository'
            item['sources'] = {relative(p): sha(p) for p in sorted((ROOT / 'backend/tools/protoc-gen-typescript-http-json').glob('*.go'))}
            item['note'] = 'Repository adapter; source files, backend module locks and actual compiler identity control its cache stamp.'
            stamp_input = run('go', 'version') + run('go', 'env', 'GOHOSTOS', 'GOHOSTARCH')
            stamp_input += ''.join(digest + '\n' for digest in item['sources'].values())
            stamp_input += sha(ROOT / 'backend/go.mod') + '\n' + sha(ROOT / 'backend/go.sum') + '\n'
            check_stamp(item['name'], hashlib.sha256(stamp_input.encode()).hexdigest())

    cached_compilers = ', '.join(sorted({item['observed_compiler'] for item in generator_records[:-2]}))

    write('generators.json', {
        'schema': 1, 'task': 'M0-12',
        'command': 'go version -m bin/gow bin/buf bin/ent bin/protoc-gen-go bin/protoc-gen-go-grpc bin/protoc-gen-go-http bin/protoc-gen-go-errors bin/protoc-gen-validate bin/protoc-gen-go-redact bin/protoc-gen-openapi bin/protoc-gen-typescript-http bin/protoc-gen-typescript-http-json',
        'inputs': {'scripts/install-generation-tools.sh': sha(ROOT / 'scripts/install-generation-tools.sh'),
                   'backend/go.mod': sha(ROOT / 'backend/go.mod'), 'backend/go.sum': sha(ROOT / 'backend/go.sum')},
        'notes': ['These are build-only tools; their independently selected dependencies do not replace backend runtime dependencies.',
                  f'The first ten cached Go tools were built by {cached_compilers} and satisfy the pinned package/version identity; the current project compiler is {GO_VERSION}.',
                  'The installer retains a matching cached tool per M0-R1. Rebuilding the same pinned module with the current compiler may change build metadata without changing the version pin.',
                  'Every dependency and checksum below is the installed binary build information; local replacements are explicit.'],
    }, 'generators', generator_records)

    for name in ['go-modules.json', 'frontend-packages.json', 'generators.json']:
        path = OUT / name
        print(path.name, path.stat().st_size, sha(path))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--agent-only", action="store_true", help="export only the Agent module inventory")
    parser.add_argument("--output", required=True, type=target_directory,
                        help="new or empty directory for candidate JSON inventories; review before copying into docs/versions")
    args = parser.parse_args()
    try:
        with tempfile.TemporaryDirectory(prefix="cdn-go-version-inventory-") as work:
            temporary = pathlib.Path(work)
            candidate = temporary / "candidate"
            candidate.mkdir()
            if args.agent_only:
                export_agent(candidate)
            else:
                export(candidate, temporary)
            # Recheck after collection to refuse a concurrently populated target.
            target_directory(str(args.output))
            args.output.mkdir(parents=True, exist_ok=True)
            for path in sorted(candidate.iterdir()):
                with (args.output / path.name).open("x") as output:
                    output.write(path.read_text())
        print(f"Wrote candidate inventories to {args.output}; no repository lock was modified.")
    except (OSError, ValueError, KeyError, TypeError, argparse.ArgumentTypeError) as error:
        print(f"Version inventory export failed: {error}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
