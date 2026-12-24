#!/usr/bin/env python3
"""M9-05 / §15.7: a release must carry no private key, .env file, test credential,
debug symbol or test build. Scans the upload directory, including the archives
inside the program package.
"""
import argparse
import io
import re
import struct
import sys
import tarfile
from pathlib import Path

# A whole PEM block with a body; library code that merely names the header does not match.
PRIVATE_KEY = re.compile(rb'-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY-----(?:\\n|[\r\n])+'
                         rb'(?:[A-Za-z0-9+/=]{16,}(?:\\n|[\r\n])+){1,}-----END')
FORBIDDEN_NAMES = ('secrets.json', 'id_rsa', 'id_ed25519', 'id_ecdsa')
# Markers this repository puts on fake credentials and test-only code paths.
TEST_MARKERS = (b'TEST ONLY', b'TEST-ONLY', b'CDN_MASTER_TEST_MACHINE_DIR')
OWN_PROGRAMS = ('cdn-master', 'cdn-license', 'cdn-agent-linux-amd64', 'cdn-monitor-linux-amd64')
LIMIT = 2 * 1024**3


def sections(data):
    """Section names of a 64 bit little endian ELF file."""
    if data[:6] != b'\x7fELF\x02\x01':
        raise ValueError('not a 64 bit ELF file')
    table, = struct.unpack_from('<Q', data, 40)
    width, count, names_index = struct.unpack_from('<HHH', data, 58)
    if not table or not count:
        return []
    names_offset, = struct.unpack_from('<Q', data, table + names_index * width + 24)
    result = []
    for index in range(count):
        offset, = struct.unpack_from('<I', data, table + index * width)
        start = names_offset + offset
        result.append(data[start:data.index(b'\0', start)].decode('ascii', 'replace'))
    return result


def program_problems(data):
    problems = []
    try:
        debug = [n for n in sections(data) if n == '.symtab' or n.startswith(('.debug', '.zdebug'))]
    except (ValueError, struct.error):
        return ['不是可识别的 Linux 程序']
    if debug:
        problems.append('含调试符号：' + ', '.join(debug[:3]))
    if b'build\t-tags=production\n' not in data:
        problems.append('构建标签不是 production')
    return problems


def check(name, data, third_party):
    """Problems of one file; third party archives are only checked for secrets."""
    base = name.rsplit('/', 1)[-1]
    problems = []
    if base == '.env' or base.endswith('.env'):
        problems.append('环境变量文件')
    if PRIVATE_KEY.search(data):
        problems.append('含私钥')
    if third_party:
        return problems
    if base in FORBIDDEN_NAMES or base.endswith('.key'):
        problems.append('密钥或秘密文件名')
    problems += ['含测试标记 ' + marker.decode() for marker in TEST_MARKERS if marker in data]
    if base in OWN_PROGRAMS:
        problems += program_problems(data)
    return problems


# What install-master.sh accepts when it unpacks the program package (deploy/master).
ENTRY_PART = re.compile(r'[A-Za-z0-9][A-Za-z0-9._+\-]{0,127}\Z')


def unpackable(member):
    parts = member.name.split('/')
    return member.isfile() and len(parts) <= 6 and all(ENTRY_PART.fullmatch(part) for part in parts)


def archive(data, prefix, third_party, found, budget):
    with tarfile.open(fileobj=io.BytesIO(data), mode='r:gz') as bundle:
        for count, member in enumerate(bundle):
            name = prefix + member.name
            # Only the program package itself is unpacked by the installer.
            if not third_party and (count >= 4096 or not unpackable(member)):
                found.append(name + '：安装脚本解包时会拒绝')
                continue
            if member.isdir() or member.issym() and third_party:
                continue
            if not member.isfile():
                found.append(name + '：不是普通文件')
                continue
            budget[0] += member.size
            if budget[0] > LIMIT:
                raise ValueError('发行包解开后过大')
            content = bundle.extractfile(member).read()
            found.extend(name + '：' + problem for problem in check(name, content, third_party))
            if name.endswith(('.tar.gz', '.tgz')):
                # Components inside the package are the runtime and Filebeat.
                archive(content, name + '!', True, found, budget)


def scan(directory):
    found, budget = [], [0]
    packages = 0
    for path in sorted(Path(directory).iterdir()):
        if not path.is_file() or path.is_symlink():
            found.append(path.name + '：不是普通文件')
            continue
        data = path.read_bytes()
        found.extend(path.name + '：' + problem for problem in check(path.name, data, False))
        if path.name.endswith('.tar.gz'):
            packages += 1
            archive(data, path.name + '!', False, found, budget)
    if packages != 1:
        found.append('发行目录应当有且只有一个程序包')
    return found


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument('release', help='the upload directory')
    options = parser.parse_args(argv)
    found = scan(options.release)
    for problem in found:
        print(problem, file=sys.stderr)
    if not found:
        print('release scan: passed')
    return 1 if found else 0


if __name__ == '__main__':
    sys.exit(main())
