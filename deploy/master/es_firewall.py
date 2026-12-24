#!/usr/bin/python3 -I
"""M9-01 / §11.1: the whitelist of port 9200.

master-task runs this file without arguments (pkg/esfirewall): it hands the
wanted addresses on standard input to the root service behind a local socket and
prints what that service read back. The service can do one thing only, decide who
reaches 9200, so the master needs no network privilege of its own.

  (none)   client used by master-task
  serve    root, socket activated: apply one request and remember it
  restore  root, at boot: apply the remembered addresses
  remove   root, on purge: drop the rules
"""
import fcntl
import hashlib
import ipaddress
import json
import os
import socket
import subprocess
import sys
import tempfile
from pathlib import Path

SOCKET = '/run/cdn-go/es-firewall.sock'
NFT = '/usr/sbin/nft'
TABLE = 'cdn_go_es'
PORT = 9200
LIMIT = 4 << 20


def need(condition, message):
    if not condition:
        raise ValueError(message)


def addresses(values):
    """Single hosts only: no ranges, so a request can never open the port to everyone."""
    need(isinstance(values, list) and len(values) <= 65536, 'source_ips must be a list')
    result = []
    for value in values:
        need(isinstance(value, str) and '/' not in value and '%' not in value, 'invalid address')
        address = ipaddress.ip_address(value)
        need(not address.is_unspecified and not address.is_multicast, 'invalid address')
        result.append(address)
    return result


def desired(source_ips):
    """The same document pkg/esfirewall builds; Go compares it field by field."""
    canonical = sorted({str(a) for a in addresses(source_ips)})
    body = {'schema_version': 1, 'port': PORT, 'source_ips': canonical, 'sha256': ''}
    body['sha256'] = hashlib.sha256(json.dumps(body, separators=(',', ':')).encode()).hexdigest()
    return body


def parse(raw):
    need(len(raw) <= LIMIT, 'request too large')
    request = json.loads(raw)
    need(isinstance(request, dict) and set(request) == {'schema_version', 'port', 'source_ips', 'sha256'}, 'invalid request')
    need(request['schema_version'] == 1 and request['port'] == PORT and isinstance(request['sha256'], str), 'invalid request')
    addresses(request['source_ips'])
    return request


def ruleset(source_ips):
    """One transaction that replaces the whole table; other tables are untouched."""
    parsed = addresses(source_ips)
    sets = []
    for name, kind, version in (('allow4', 'ipv4_addr', 4), ('allow6', 'ipv6_addr', 6)):
        elements = sorted(str(a) for a in parsed if a.version == version)
        body = '\t\ttype ' + kind + '\n'
        if elements:
            body += '\t\telements = { ' + ', '.join(elements) + ' }\n'
        sets.append('\tset ' + name + ' {\n' + body + '\t}\n')
    return ('table inet ' + TABLE + '\n'
            'delete table inet ' + TABLE + '\n'
            'table inet ' + TABLE + ' {\n' + ''.join(sets) +
            '\tchain input {\n'
            '\t\ttype filter hook input priority -10; policy accept;\n'
            '\t\tiifname "lo" accept\n'
            '\t\ttcp dport ' + str(PORT) + ' ip saddr @allow4 accept\n'
            '\t\ttcp dport ' + str(PORT) + ' ip6 saddr @allow6 accept\n'
            '\t\ttcp dport ' + str(PORT) + ' drop\n'
            '\t}\n'
            '}\n')


def nft(args, data=None):
    result = subprocess.run([NFT, *args], input=data, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                            timeout=5, check=False)
    if result.returncode != 0:
        sys.stderr.write(result.stderr.decode(errors='replace')[-2000:])
        raise ValueError('nft failed')
    return result.stdout


def read_back(run=nft):
    """Addresses the kernel holds now, and that the closing rule is in place."""
    listing = json.loads(run(['-j', 'list', 'table', 'inet', TABLE]))['nftables']
    found, rules = [], []
    for item in listing:
        if 'set' in item:
            found += item['set'].get('elem', [])
        if 'rule' in item:
            rules.append(item['rule']['expr'])
    need(len(rules) == 4 and any('drop' in part for part in rules[-1]), 'the closing rule is missing')
    return sorted(str(a) for a in addresses(found))


def apply(source_ips, run=nft):
    run(['-f', '-'], ruleset(source_ips).encode())
    need(read_back(run) == sorted(str(a) for a in addresses(source_ips)), 'read back differs')


def write_state(directory, document):
    handle, temporary = tempfile.mkstemp(dir=directory, prefix='.desired-')
    with os.fdopen(handle, 'w') as stream:
        os.fchmod(stream.fileno(), 0o644)
        json.dump(document, stream)
        stream.flush()
        os.fsync(stream.fileno())
    os.replace(temporary, directory / 'desired.json')


def serve(raw, directory, run=nft):
    request = parse(raw)
    with (directory / '.lock').open('w') as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        apply(request['source_ips'], run)
        write_state(directory, request)
    return json.dumps({**request, 'readback': True}, separators=(',', ':'))


def restore(directory, run=nft):
    apply(parse((directory / 'desired.json').read_bytes())['source_ips'], run)


def client(raw, path=SOCKET):
    with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as stream:
        stream.settimeout(8)
        stream.connect(path)
        stream.sendall(raw)
        stream.shutdown(socket.SHUT_WR)
        answer = b''
        while len(answer) <= LIMIT:
            block = stream.recv(65536)
            if not block:
                break
            answer += block
    need(answer and len(answer) <= LIMIT, 'the firewall service gave no answer')
    return answer


def main(argv):
    directory = Path(__file__).resolve().parent
    mode = argv[0] if argv else ''
    if mode == '':
        sys.stdout.buffer.write(client(sys.stdin.buffer.read(LIMIT + 1)))
    elif mode == 'serve':
        sys.stdout.write(serve(sys.stdin.buffer.read(LIMIT + 1), directory))
    elif mode == 'restore':
        restore(directory)
    elif mode == 'remove':
        nft(['-f', '-'], ('table inet ' + TABLE + '\ndelete table inet ' + TABLE + '\n').encode())
    else:
        raise ValueError('unknown mode')
    return 0


if __name__ == '__main__':
    try:
        sys.exit(main(sys.argv[1:]))
    except (ValueError, OSError, KeyError, subprocess.TimeoutExpired) as error:
        print('es-firewall: ' + str(error), file=sys.stderr)
        sys.exit(1)
