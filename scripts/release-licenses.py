#!/usr/bin/env python3
"""M9-05: list the third party code actually shipped in a master release.

Go modules come from the build information of each program, web packages from
`pnpm licenses list --prod --json`. An unrecognised or copyleft license stops the
release unless it is reviewed below.
"""
import argparse
import json
import re
import subprocess
import sys
from pathlib import Path

ALLOWED = {'MIT', 'MIT/X11', 'Apache-2.0', 'BSD', 'BSD-2-Clause', 'BSD-3-Clause', 'ISC', 'MPL-2.0',
           'Unlicense', 'Python-2.0', 'BlueOak-1.0.0', 'CC-BY-4.0', '0BSD', 'CC0-1.0'}
# Looked at by hand: the reason is printed in the list.
REVIEWED = {
    'go:github.com/golang/freetype': '双许可（FreeType License 或 GPLv2+），本发行选用 FreeType License',
    'npm:buffers': '包未声明许可证；经 exceljs 的 Node 端依赖引入',
}
LICENSE_FILE = re.compile(r'(?i)^(licen[cs]e|copying|notice)([._-].*)?$')


def classify(text):
    # Order matters: MPL text names the GPL, and several files quote each other.
    if 'Mozilla Public License' in text and '2.0' in text:
        return 'MPL-2.0'
    if 'GNU AFFERO' in text:
        return 'AGPL'
    if 'GNU LESSER GENERAL PUBLIC' in text:
        return 'LGPL'
    if 'Apache License' in text and 'Version 2.0' in text:
        return 'Apache-2.0'
    if re.search(r'Permission is hereby granted,\s+free of\s+charge', text):
        return 'MIT'
    if re.search(r'Redistribution\s+and\s+use\s+in\s+source\s+and\s+binary', text):
        return 'BSD'
    if re.search(r'Permission\s+to\s+use,\s+copy,\s+modify,\s+and', text):
        return 'ISC'
    if 'GNU GENERAL PUBLIC LICENSE' in text:
        return 'GPL'
    return 'UNKNOWN'


def allowed(expression):
    """An SPDX expression is acceptable when one OR branch holds only allowed AND terms."""
    branches = expression.strip('() ').split(' OR ')
    return any(all(term.strip('() ') in ALLOWED for term in branch.split(' AND ')) for branch in branches)


def texts(directory):
    return [(p.name, p.read_text(errors='replace')) for p in sorted(directory.iterdir())
            if p.is_file() and LICENSE_FILE.match(p.name)]


def go_dependencies(build_information):
    """module -> version from `go version -m`; a replacement overrides the line before it."""
    result, last = {}, None
    for line in build_information.splitlines():
        parts = line.split('\t')[1:]
        if len(parts) >= 3 and parts[0] == 'dep':
            last = parts[1]
            result[last] = (parts[1], parts[2])
        elif len(parts) >= 2 and parts[0] == '=>' and last:
            result[last] = (parts[1], parts[2] if len(parts) > 2 else '')
    return result


def module_directory(cache, path, version):
    escape = lambda value: re.sub(r'[A-Z]', lambda m: '!' + m.group(0).lower(), value)
    return Path(cache) / (escape(path) + '@' + escape(version))


def go_components(programs, cache, build_information):
    modules = {}
    for program in programs:
        for name, target in go_dependencies(build_information(program)).items():
            modules[(name, target)] = None
    result = []
    for name, (path, version) in sorted(modules):
        if path.startswith(('.', '/')):
            continue  # a directory of this repository
        if not version:
            raise ValueError('依赖没有版本：' + path)
        directory = module_directory(cache, path, version)
        if not directory.is_dir():
            raise ValueError('模块缓存中没有 ' + path + '@' + version)
        files = texts(directory)
        kinds = sorted({classify(text) for file, text in files if not file.lower().startswith('notice')})
        result.append(('go', name, version, ' AND '.join(kinds) or 'UNKNOWN', files))
    return result


def web_components(report):
    result = []
    for license_name, packages in report.items():
        for package in packages:
            for version, path in zip(package['versions'], package['paths']):
                directory = Path(path)
                result.append(('npm', package['name'], version, license_name,
                               texts(directory) if directory.is_dir() else []))
    return sorted(result, key=lambda item: (item[1], item[2]))


def document(components, extra):
    refused = [kind + ':' + name + '@' + version + ' (' + license_name + ')'
               for kind, name, version, license_name, _ in components
               if not allowed(license_name) and kind + ':' + name not in REVIEWED]
    if refused:
        raise ValueError('以下依赖的许可证需要人工判定：\n  ' + '\n  '.join(refused))
    lines = ['羽驿主控发行包第三方许可清单', '',
             'OpenResty 运行包和 Filebeat 的许可文件随各自的压缩包提供。Filebeat 按 Elastic 的许可条款提供，本发行不修改它。', '',
             '一、组件', '']
    for kind, name, version, license_name, _ in components:
        reason = REVIEWED.get(kind + ':' + name)
        lines.append(kind + '  ' + name + '  ' + version + '  ' + license_name + ('  — ' + reason if reason else ''))
    lines += ['', '二、许可文本', '']
    for kind, name, version, _, files in [*extra, *components]:
        for file, text in files:
            lines += ['=' * 72, kind + '  ' + name + '  ' + version + '  ' + file, '=' * 72, text.rstrip(), '']
    return '\n'.join(lines) + '\n'


def run(*command):
    return subprocess.run(command, capture_output=True, text=True, check=True).stdout


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument('--program', action='append', required=True, help='a built Go program')
    parser.add_argument('--web-json', required=True, help='output of pnpm licenses list --prod --json')
    parser.add_argument('--output', required=True)
    options = parser.parse_args(argv)
    cache = run('go', 'env', 'GOMODCACHE').strip()
    root = Path(run('go', 'env', 'GOROOT').strip())
    components = go_components(options.program, cache, lambda program: run('go', 'version', '-m', program))
    components += web_components(json.loads(Path(options.web_json).read_text()))
    standard = [('go', 'standard library', run('go', 'env', 'GOVERSION').strip(), 'BSD', texts(root))]
    Path(options.output).write_text(document(components, standard))
    print('third party components:', len(components))
    return 0


if __name__ == '__main__':
    try:
        sys.exit(main())
    except (ValueError, OSError, subprocess.CalledProcessError) as error:
        print(error, file=sys.stderr)
        sys.exit(1)
