#!/bin/bash
# 羽驿主控安装程序（总体规格 §15.2）。发行打包时写入发行公钥和授权中心地址。
# 本脚本只做环境检查、下载和验签；验签通过之前不解压、不执行包内任何内容。
set -eu
umask 022
if [ "$(id -u)" -ne 0 ]; then
  echo "请用 root 执行" >&2
  exit 1
fi
if ! command -v python3 >/dev/null 2>&1 || ! command -v openssl >/dev/null 2>&1; then
  apt-get update -qq
  DEBIAN_FRONTEND=noninteractive apt-get install -y -qq python3 openssl ca-certificates >/dev/null
fi
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cat > "$work/fetch.py" <<'PYTHON'
import argparse
import base64
import getpass
import hashlib
import ipaddress
import json
import os
import platform
import re
import shutil
import socket
import subprocess
import sys
import tarfile
import tempfile
import urllib.error
import urllib.request
from pathlib import Path

RELEASE_KEY = '@CDN_RELEASE_PUBLIC_KEY@'
LICENSE_URL = '@CDN_LICENSE_URL@'
ROOT = Path('/opt/cdn-go')
SYSTEMS = ('ubuntu:22.04', 'ubuntu:24.04', 'debian:12', 'debian:13')
NAME = re.compile(r'[A-Za-z0-9][A-Za-z0-9._+\-]{0,127}\Z')
LIMIT = 2 * 1024**3


def need(condition, message):
    if not condition:
        raise ValueError(message)


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *_args):
        return None


class Center:
    """The license center's public download interface (§14.5)."""

    def __init__(self, base):
        need(re.fullmatch(r'https://[A-Za-z0-9.-]+(:[0-9]{1,5})?', base), '授权中心地址必须是 https://主机[:端口]')
        self.base = base
        self.opener = urllib.request.build_opener(NoRedirect())

    def open(self, path, token='', body=None):
        request = urllib.request.Request(self.base + path, data=None if body is None else json.dumps(body).encode())
        if body is not None:
            request.add_header('Content-Type', 'application/json')
        if token:
            request.add_header('Authorization', 'Bearer ' + token)
        try:
            return self.opener.open(request, timeout=60)
        except urllib.error.HTTPError as error:
            try:
                reason = str(json.loads(error.read(65536)).get('reason', ''))
            except (ValueError, AttributeError):
                reason = ''
            raise ValueError('授权中心拒绝请求：HTTP ' + str(error.code) + ' ' + re.sub(r'[^A-Z0-9_]', '', reason)) from error
        except OSError as error:
            raise ValueError('无法连接授权中心 ' + self.base) from error

    def call(self, path, token='', body=None):
        with self.open(path, token, body) as response:
            return json.loads(response.read(1 << 20))

    def download(self, path, token, target, size):
        digest, total = hashlib.sha256(), 0
        with self.open(path, token) as response, target.open('wb') as stream:
            while True:
                block = response.read(1 << 20)
                if not block:
                    break
                total += len(block)
                need(total <= size, '下载内容超过清单声明的大小')
                digest.update(block)
                stream.write(block)
        need(total == size, '下载不完整，请重试')
        return digest.hexdigest()


def read_record(root):
    path = root / 'conf/install.json'
    return json.loads(path.read_text()) if path.exists() else None


def preflight(options, record, root=ROOT, units=Path('/etc/systemd/system'), release=Path('/etc/os-release')):
    """§15.2 step 1."""
    need(platform.system() == 'Linux' and platform.machine() == 'x86_64', '只支持 x86_64 Linux')
    need(Path('/run/systemd/system').is_dir(), '需要 systemd')
    entries = dict(line.split('=', 1) for line in release.read_text().splitlines() if '=' in line)
    system = entries.get('ID', '').strip('"') + ':' + entries.get('VERSION_ID', '').strip('"')
    need(system in SYSTEMS, '不支持的系统 ' + system + '，本版本支持 Ubuntu 22.04/24.04 和 Debian 12/13')
    for name in ('cdn-agent', 'cdn-edge', 'cdn-monitor'):
        need(not (units / (name + '.service')).exists(), '本机已安装节点或监控点，主控须单独部署')
    need(record is not None or not (root / 'bin/cdn-master').exists(), '发现没有安装记录的主控程序，不做任何改动')
    memory = os.sysconf('SC_PAGE_SIZE') * os.sysconf('SC_PHYS_PAGES')
    need(memory >= 3.7 * 1024**3, '内存不足：至少 4 GB，建议 8 GB')
    usage = shutil.disk_usage(root.parent)
    need(usage.total >= 45 * 1024**3, '磁盘不足：至少 50 GB')
    need(usage.free >= 15 * 1024**3, '磁盘剩余空间不足 15 GB')
    state = (record or {}).get('state')
    if state == 'installing':
        return
    ports = [80, 443, options.comm_port or (record or {}).get('comm_port') or 18443]
    if record is None:
        ports += [6379] + ([] if options.no_es else [9200]) + ([] if options.pg_dsn else [5432])
    for port in ports:
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as probe:
            probe.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
            try:
                probe.bind(('0.0.0.0', port))
                probe.listen(1)
            except OSError as error:
                raise ValueError('端口 ' + str(port) + ' 已被占用') from error


def openssl(*args):
    result = subprocess.run(['openssl', *map(str, args)], stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                            timeout=60, check=False)
    need(result.returncode == 0, '发行清单签名校验失败')
    return result.stdout


def verify_manifest(signed_text, public_der, version, work):
    """The pkg/licenseproto release signature, checked with the key stamped into this script."""
    need(len(public_der) == 44 and public_der[:12] == bytes.fromhex('302a300506032b6570032100'), '发行公钥无效')
    signed = json.loads(signed_text)
    need(set(signed) == {'manifest', 'signature'}, '发行清单格式不对')
    manifest = signed['manifest']
    need(re.fullmatch(r'[A-Za-z0-9_-]{86}', signed['signature']), '发行清单签名格式不对')
    pem = ('-----BEGIN PUBLIC KEY-----\n' + base64.b64encode(public_der).decode() + '\n-----END PUBLIC KEY-----\n')
    (work / 'public.pem').write_text(pem)
    raw = json.dumps(manifest, sort_keys=True, separators=(',', ':'), ensure_ascii=True).encode()
    (work / 'message').write_bytes(b'cdn-go-release-manifest-v1\n' + raw)
    (work / 'signature').write_bytes(base64.urlsafe_b64decode(signed['signature'] + '=='))
    openssl('pkeyutl', '-verify', '-pubin', '-inkey', work / 'public.pem', '-rawin', '-in', work / 'message',
            '-sigfile', work / 'signature')
    need(manifest.get('schema') == 'v1' and manifest.get('version') == version, '发行清单版本与 --ver 不一致')
    files = {}
    for item in manifest.get('files', []):
        need(NAME.fullmatch(item['name']) and re.fullmatch(r'[0-9a-f]{64}', item['sha256']) and
             type(item['size']) is int and 0 < item['size'] <= LIMIT and item['name'] not in files, '发行清单文件项无效')
        files[item['name']] = item
    return files


def extract(archive, target):
    """Only regular files below the target; modes are fixed here, never taken as given."""
    total = 0
    with tarfile.open(archive, 'r:gz') as bundle:
        for count, member in enumerate(bundle):
            parts = member.name.split('/')
            need(count < 4096 and member.isfile() and len(parts) <= 6 and all(NAME.fullmatch(p) for p in parts),
                 '程序包含有不允许的条目')
            total += member.size
            need(total <= LIMIT, '程序包解开后过大')
            path = target.joinpath(*parts)
            path.parent.mkdir(parents=True, exist_ok=True)
            with bundle.extractfile(member) as source, path.open('xb') as stream:
                shutil.copyfileobj(source, stream)
            os.chmod(path, 0o755 if member.mode & 0o111 else 0o644)
    for directory in [target, *[p for p in target.rglob('*') if p.is_dir()]]:
        os.chmod(directory, 0o755)


def parameters(options, record):
    """Catch unreplaced placeholders before anything is downloaded."""
    if record is None:
        try:
            address = ipaddress.IPv4Address(options.master_ip or '')
        except ValueError as error:
            raise ValueError('请用 --master-ip 指定主控公网 IPv4 地址') from error
        need(not (address.is_loopback or address.is_unspecified or address.is_multicast), '--master-ip 必须是节点可以访问的地址')
    if record is None and options.no_es:
        need(re.fullmatch(r'https://(\[[0-9a-fA-F:.]+\]|[A-Za-z0-9.-]+)(:[0-9]{1,5})?/?', options.es_url or ''),
             '请用 --es-url 指定外部 Elasticsearch，格式 https://主机[:端口]')
        need(options.es_user, '请用 --es-user 指定外部 Elasticsearch 账号')
        need(options.es_ca and Path(options.es_ca).is_file(), '请用 --es-ca 指定签发外部 Elasticsearch 证书的 CA 文件')
    for value in (options.admin_domain, options.user_domain):
        need(value is None or re.fullmatch(r'[A-Za-z0-9.-]{1,253}', value), '请把命令中的域名换成实际域名：' + str(value))


def activation_code(record):
    code = os.environ.get('CDN_ACTIVATION_CODE', '').strip()
    if not code and (record or {}).get('state') != 'installed':
        try:
            code = getpass.getpass('请输入激活码（本机公网 IP 已绑定授权时可直接回车）：').strip()
        except (EOFError, OSError):
            code = ''
    need(len(code) <= 128, '激活码过长')
    return code


def fetch(options, code, center, public_der, script, root=ROOT):
    """§15.2 step 3: token, signed manifest, package; returns the verified release directory."""
    releases = root / 'releases'
    target = releases / options.ver
    if (target / '.verified').exists():
        print('      使用已校验过的程序包 ' + str(target), flush=True)
        return target
    releases.mkdir(mode=0o755, parents=True, exist_ok=True)
    token = ''
    if code:
        try:
            token = center.call('/license/client/v1/download-token',
                                body={'release_id': options.release_id, 'activation_code': code})['token']
        except ValueError as error:
            # An already bound address downloads without a code. / 已绑定 IP 免令牌。
            print('      ' + str(error) + '，改按本机公网 IP 下载', flush=True)
    release = center.call('/license/client/v1/releases/' + options.release_id + '/manifest', token)
    signed = release.get('signedManifest') or release.get('signed_manifest')
    need(isinstance(signed, str), '授权中心返回的发行清单不完整')
    with tempfile.TemporaryDirectory(dir=releases, prefix='.download-') as temporary:
        work = Path(temporary)
        files = verify_manifest(signed, public_der, options.ver, work)
        package = 'cdn-master-' + options.ver + '-linux-amd64.tar.gz'
        need(set(files) == {'install-master.sh', package}, '发行清单的文件与预期不符')
        need(hashlib.sha256(script.read_bytes()).hexdigest() == files['install-master.sh']['sha256'],
             '本安装脚本与该发行版本不一致，请重新按下载页命令获取')
        print('      下载程序包（' + str(files[package]['size'] // (1 << 20)) + ' MB）', flush=True)
        archive = work / package
        digest = center.download('/license/download/v1/releases/' + options.release_id + '/files/' + package,
                                 token, archive, files[package]['size'])
        need(digest == files[package]['sha256'], '程序包 SHA-256 不符')
        staging = work / 'release'
        staging.mkdir()
        extract(archive, staging)
        stamped = base64.b64decode(''.join((staging / 'release-public.pem').read_text().split('-----')[2].split()))
        need(stamped == public_der, '程序包内的发行公钥与本脚本不一致')
        (staging / '.verified').write_text(digest + '\n')
        if target.exists():
            shutil.rmtree(target)
        os.rename(staging, target)
    return target


def main(argv):
    script, arguments = Path(argv[0]), argv[1:]
    parser = argparse.ArgumentParser(add_help=False, allow_abbrev=False)
    parser.add_argument('--ver')
    parser.add_argument('--license-url', default=LICENSE_URL)
    parser.add_argument('--release-id')
    parser.add_argument('--pg-dsn', default=os.environ.get('CDN_PG_DSN'))
    parser.add_argument('--comm-port', type=int)
    parser.add_argument('--no-es', action='store_true')
    parser.add_argument('--es-url')
    parser.add_argument('--es-user')
    parser.add_argument('--es-ca')
    parser.add_argument('--master-ip')
    parser.add_argument('--admin-domain')
    parser.add_argument('--user-domain')
    options, _rest = parser.parse_known_args(arguments)
    need(not RELEASE_KEY.startswith('@'), '这是未经发行打包的模板脚本，请从授权中心下载页获取')
    need(options.ver and NAME.fullmatch(options.ver), '缺少或无效的 --ver')
    need(options.release_id and re.fullmatch(r'[1-9][0-9]{0,18}', options.release_id), '缺少或无效的 --release-id')
    record = read_record(ROOT)
    if record and record.get('state') == 'installed':
        print('主控已经安装（版本 ' + record['version'] + '），不做任何改动。')
        return 0
    parameters(options, record)
    print('[1/9] 检查系统环境', flush=True)
    preflight(options, record)
    code = activation_code(record)
    print('[2/9] 下载并校验主控程序包', flush=True)
    release = fetch(options, code, Center(options.license_url.rstrip('/')), base64.b64decode(RELEASE_KEY), script)
    environment = {**os.environ, 'CDN_ACTIVATION_CODE': code, 'PYTHONDONTWRITEBYTECODE': '1'}
    if '--license-url' not in arguments:
        arguments = arguments + ['--license-url', options.license_url]
    return subprocess.call([sys.executable, str(release / 'share/install.py'), '--release-dir', str(release), *arguments],
                           env=environment)


if __name__ == '__main__':
    try:
        sys.exit(main(sys.argv[1:]))
    except (ValueError, OSError, KeyError, tarfile.TarError) as error:
        print('安装中止：' + str(error), file=sys.stderr)
        sys.exit(1)
PYTHON
python3 "$work/fetch.py" "$0" "$@"
