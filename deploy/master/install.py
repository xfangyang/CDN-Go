#!/usr/bin/env python3
"""M9-01: master installation and removal (§15.2). Runs from an already verified release.

Every change to the machine goes through Host, so tests run the whole flow on a
temporary root. Passwords travel in files, environment or standard input, never
in arguments, and are never printed.
"""
import argparse
import base64
import datetime
import getpass
import grp
import http.client
import ipaddress
import json
import os
import platform
import pwd
import re
import shutil
import socket
import ssl
import subprocess
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path

import es_firewall
import generate

ROOT = Path('/opt/cdn-go')
USER = 'cdn-master'
SYSTEMS = ('ubuntu:22.04', 'ubuntu:24.04', 'debian:12', 'debian:13')
# §15.2: official repositories. Each key file must hold exactly the pinned primary key.
REPOSITORIES = {
    'pgdg': ('https://www.postgresql.org/media/keys/ACCC4CF8.asc', 'B97B0AFCAA1A47F044F244A07FCC7D46ACCC4CF8',
             'https://apt.postgresql.org/pub/repos/apt @CODENAME@-pgdg main'),
    'redis': ('https://packages.redis.io/keys/deb', '7D18B3118601AE8E7164060C1DAFBC586C45B649',
              'https://packages.redis.io/deb @CODENAME@ main'),
    'elastic': ('https://artifacts.elastic.co/GPG-KEY-elasticsearch', '46095ACC8548582C1A2699A9D27D666CD88E42B4',
                'https://artifacts.elastic.co/packages/9.x/apt stable main'),
}
# Elasticsearch stays at the Filebeat version shipped for nodes; Redis at 7.2.
ES_VERSION = '9.5.4'
REDIS_VERSION = '6:7.2.*'
PINS = ('Package: redis redis-server redis-tools\nPin: version ' + REDIS_VERSION + '\nPin-Priority: 1001\n\n'
        'Package: elasticsearch\nPin: version ' + ES_VERSION + '\nPin-Priority: 1001\n')
ES_URL = 'https://127.0.0.1:9200'


def need(condition, message):
    if not condition:
        raise ValueError(message)


def step(number, text):
    print('[%d/9] %s' % (number, text), flush=True)


def note(text):
    print('      ' + text, flush=True)


def domain(value):
    value = value.strip().lower().rstrip('.')
    need(len(value) <= 253 and re.search(r'[a-z]', value) and
         all(re.fullmatch(r'[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?', label) for label in value.split('.')),
         '域名格式不正确：' + value)
    return value


def es_call(url, ca, user, password, method, path, body=None):
    """One Elasticsearch request that trusts only the given authority, as the master does."""
    context = ssl.create_default_context(cafile=str(ca))
    # Go accepts authorities without key identifiers, such as the ones Elasticsearch generates.
    context.verify_flags &= ~getattr(ssl, 'VERIFY_X509_STRICT', 0)
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}),
                                         urllib.request.HTTPSHandler(context=context))
    request = urllib.request.Request(url + path, method=method,
                                     data=None if body is None else json.dumps(body).encode())
    request.add_header('Authorization', 'Basic ' + base64.b64encode((user + ':' + password).encode()).decode())
    request.add_header('Content-Type', 'application/json')
    with opener.open(request, timeout=60) as response:
        return json.loads(response.read(8 << 20) or b'{}')


def read_system(path=Path('/etc/os-release')):
    entries = {}
    for line in path.read_text().splitlines():
        if '=' in line:
            key, value = line.split('=', 1)
            entries[key] = value.strip('"\'')
    name = entries.get('ID', '') + ':' + entries.get('VERSION_ID', '')
    need(name in SYSTEMS, '不支持的系统，本版本支持 Ubuntu 22.04/24.04 和 Debian 12/13')
    codename = entries.get('VERSION_CODENAME', '')
    need(re.fullmatch(r'[a-z]+', codename), '无法识别系统代号')
    return codename


def primary_keys(listing):
    """Fingerprints of the primary keys in `gpg --show-keys --with-colons` output."""
    lines = listing.splitlines()
    return [lines[i + 1].split(':')[9] for i, line in enumerate(lines[:-1]) if line.startswith('pub:')]


class Host:
    """The only code that changes the machine outside the installation root."""

    log = None

    def command(self, args, *, env=None, data=None, timeout=600, quiet=False, cwd=None):
        # Output may carry secrets (package scripts print them), so only errors are kept, for root.
        result = subprocess.run([str(a) for a in args], input=data, env=env, stdout=subprocess.PIPE,
                                stderr=subprocess.PIPE, timeout=timeout, check=False, cwd=cwd)
        if result.returncode != 0:
            detail = ''
            if self.log is not None and not quiet:
                handle = os.open(self.log, os.O_WRONLY | os.O_APPEND | os.O_CREAT, 0o600)
                with os.fdopen(handle, 'wb') as stream:
                    stream.write(result.stderr[-8192:])
                detail = '，错误输出见 ' + str(self.log)
            raise ValueError('命令执行失败：' + Path(str(args[0])).name + '（退出码 ' + str(result.returncode) + '）' + detail)
        return result.stdout

    def apt(self, *args):
        self.command(['apt-get', '-y', '-o', 'DPkg::Lock::Timeout=600', '-o', 'Dpkg::Options::=--force-confold', *args],
                     env={**os.environ, 'DEBIAN_FRONTEND': 'noninteractive'}, timeout=3600)

    def fetch(self, url):
        with urllib.request.urlopen(url, timeout=60) as response:
            return response.read(1 << 20)

    def repositories(self, codename, local_es):
        self.apt('update')
        self.apt('install', '--no-install-recommends', 'ca-certificates', 'gnupg', 'openssl')
        Path('/usr/share/keyrings').mkdir(mode=0o755, exist_ok=True)
        for name, (key_url, fingerprint, source) in REPOSITORIES.items():
            if name == 'elastic' and not local_es:
                continue
            key = Path('/usr/share/keyrings/cdn-go-' + name + '.asc')
            generate.write(key, self.fetch(key_url), 0o644)
            listing = self.command(['gpg', '--batch', '--show-keys', '--with-colons', key]).decode()
            if primary_keys(listing) != [fingerprint]:
                key.unlink()
                raise ValueError(name + ' 软件源签名密钥指纹不符，已停止')
            generate.write(Path('/etc/apt/sources.list.d/cdn-go-' + name + '.list'),
                           'deb [signed-by=' + str(key) + '] ' + source.replace('@CODENAME@', codename) + '\n', 0o644)
        generate.write(Path('/etc/apt/preferences.d/cdn-go'), PINS, 0o644)
        self.apt('update')

    def packages(self, external_database, firewall, local_es):
        names = ['redis-server=' + REDIS_VERSION, 'redis-tools=' + REDIS_VERSION]
        if local_es:
            names.append('elasticsearch=' + ES_VERSION)
        if firewall:
            # Only the nft command; the distribution's nftables.service stays as it is.
            names.append('nftables')
        if not external_database:
            names.append('postgresql-17')
        self.apt('install', '--no-install-recommends', *names)

    def account(self):
        try:
            pwd.getpwnam(USER)
        except KeyError:
            self.command(['useradd', '--system', '--user-group', '--no-create-home', '--shell', '/usr/sbin/nologin', USER])

    def own(self, path, user=USER, group=USER):
        # Never follow a link the service account could have left behind.
        os.chown(path, pwd.getpwnam(user).pw_uid, grp.getgrnam(group).gr_gid, follow_symlinks=False)

    def postgres(self, password):
        self.command(['systemctl', 'enable', '--now', 'postgresql.service'])
        # The password reaches the server on standard input only.
        sql = ("SET log_statement = 'none';\nSET log_min_error_statement = 'panic';\n"
               "SELECT 'CREATE ROLE cdn_master LOGIN' WHERE NOT EXISTS "
               "(SELECT FROM pg_roles WHERE rolname = 'cdn_master') \\gexec\n"
               "ALTER ROLE cdn_master PASSWORD '" + password + "';\n"
               "SELECT 'CREATE DATABASE cdn_master OWNER cdn_master' WHERE NOT EXISTS "
               "(SELECT FROM pg_database WHERE datname = 'cdn_master') \\gexec\n")
        self.command(['runuser', '-u', 'postgres', '--', 'psql', '-d', 'postgres', '-v', 'ON_ERROR_STOP=1'],
                     data=sql.encode(), quiet=True)

    def redis(self, password):
        extra, main = Path('/etc/redis/cdn-go.conf'), Path('/etc/redis/redis.conf')
        generate.write(extra, 'requirepass ' + password + '\nappendonly yes\nbind 127.0.0.1 -::1\n', 0o640)
        shutil.chown(extra, 'redis', 'redis')
        content = main.read_text()
        include = 'include ' + str(extra) + '\n'
        if include not in content:
            with main.open('a') as stream:
                stream.write('\n' + include)
        self.command(['systemctl', 'enable', 'redis-server.service'])
        self.command(['systemctl', 'restart', 'redis-server.service'])

    def firewall(self, root, release, master_ip):
        """Closes 9200 before Elasticsearch first listens; master-task adds the nodes later."""
        program = root / 'firewall/es-firewall'
        generate.write(program, (release / 'share/es_firewall.py').read_bytes(), 0o755)
        state = root / 'firewall/desired.json'
        if not state.exists():
            generate.write(state, json.dumps(es_firewall.desired([master_ip])), 0o644)
        for name, content in generate.firewall_units(root).items():
            generate.write(Path('/etc/systemd/system') / name, content, 0o644)
        self.command(['systemctl', 'daemon-reload'])
        self.command(['systemctl', 'enable', 'cdn-master-es-firewall-restore.service'])
        self.command(['systemctl', 'restart', 'cdn-master-es-firewall-restore.service'])
        self.command(['systemctl', 'enable', '--now', 'cdn-master-es-firewall.socket'])

    def stop_firewall_requests(self):
        """The programs are gone but Elasticsearch still runs: the rules themselves stay."""
        if (Path('/etc/systemd/system') / 'cdn-master-es-firewall.socket').exists():
            self.command(['systemctl', 'disable', '--now', 'cdn-master-es-firewall.socket'])

    def remove_firewall(self, root):
        directory = Path('/etc/systemd/system')
        restore = 'cdn-master-es-firewall-restore.service'
        if (directory / restore).exists():
            self.command(['systemctl', 'disable', '--now', restore])
        program = root / 'firewall/es-firewall'
        if program.exists() and Path(es_firewall.NFT).exists():
            self.command([program, 'remove'])
        for name in generate.FIREWALL_UNITS:
            (directory / name).unlink(missing_ok=True)
        self.command(['systemctl', 'daemon-reload'])

    def local_address(self, ip):
        try:
            with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as probe:
                probe.bind((ip, 0))
            return True
        except OSError:
            return False

    def memory(self):
        return os.sysconf('SC_PAGE_SIZE') * os.sysconf('SC_PHYS_PAGES')

    def elasticsearch(self, root, es_dir, master_ip, bootstrap_password):
        base = Path('/etc/elasticsearch')
        certs = base / 'certs/cdn-go'
        certs.mkdir(mode=0o750, parents=True, exist_ok=True)
        for source, name in (('ca.crt', 'ca.crt'), ('es.crt', 'es.crt'), ('es.key', 'es.key')):
            generate.write(certs / name, (root / 'conf/es' / source).read_bytes(), 0o640)
            shutil.chown(certs / name, 'root', 'elasticsearch')
        shutil.chown(certs, 'root', 'elasticsearch')
        shutil.chown(certs.parent, 'root', 'elasticsearch')
        os.chmod(certs.parent, 0o750)
        config = base / 'elasticsearch.yml'
        original = base / 'elasticsearch.yml.cdn-go.orig'
        if not original.exists():
            shutil.copy2(config, original)
        generate.write(config, generate.elasticsearch_config(es_dir, master_ip, self.local_address(master_ip)), 0o660)
        shutil.chown(config, 'root', 'elasticsearch')
        size = str(generate.heap_gigabytes(self.memory())) + 'g'
        generate.write(base / 'jvm.options.d/cdn-go.options', '-Xms' + size + '\n-Xmx' + size + '\n', 0o644)
        es_dir.mkdir(mode=0o750, parents=True, exist_ok=True)
        shutil.chown(es_dir, 'elasticsearch', 'elasticsearch')
        # The package writes its own passwords at install time; they would override ours.
        keystore = '/usr/share/elasticsearch/bin/elasticsearch-keystore'
        present = self.command([keystore, 'list']).decode().split()
        for name in present:
            if name == 'autoconfiguration.password_hash' or name.startswith('xpack.security.') and name.endswith('secure_password'):
                self.command([keystore, 'remove', name])
        self.command([keystore, 'add', '-x', '-f', 'bootstrap.password'], data=bootstrap_password.encode(), quiet=True)
        self.command(['systemctl', 'daemon-reload'])
        self.command(['systemctl', 'enable', 'elasticsearch.service'])
        self.command(['systemctl', 'restart', 'elasticsearch.service'], timeout=900)

    def es_request(self, root, password, method, path, body=None):
        return es_call(ES_URL, root / 'conf/es/ca.crt', 'elastic', password, method, path, body)

    def check_elasticsearch(self, url, ca, user, password):
        """An external cluster is only read: version, then the account's privileges."""
        role = generate.ES_ROLE
        wanted = {'cluster': role['cluster'], 'index': role['indices']}
        try:
            version = es_call(url, ca, user, password, 'GET', '/')['version']['number']
            need(version.split('.')[0] == '9', '外部 Elasticsearch 版本为 ' + version + '，需要 9.x')
            held = es_call(url, ca, user, password, 'POST', '/_security/user/_has_privileges', wanted)
        except urllib.error.HTTPError as error:
            need(error.code != 401, '外部 Elasticsearch 账号或密码错误')
            if error.code == 403:
                held = {'has_all_requested': False}
            else:
                raise ValueError('外部 Elasticsearch 返回 HTTP ' + str(error.code)) from error
        except (OSError, KeyError, TypeError, json.JSONDecodeError, http.client.HTTPException) as error:
            reason = getattr(error, 'reason', error)
            raise ValueError('无法连接外部 Elasticsearch ' + url + '：' + str(reason)) from error
        need(held.get('has_all_requested') is True,
             '账号 ' + user + ' 权限不足。请在该 Elasticsearch 上给它授予包含下列权限的角色：' +
             json.dumps(role, separators=(',', ':')))

    def wait_elasticsearch(self, root, password):
        for _ in range(150):
            try:
                self.es_request(root, password, 'GET', '/_cluster/health')
                return
            except (OSError, ValueError):
                time.sleep(2)
        raise ValueError('Elasticsearch 启动超时，见 /var/log/elasticsearch')

    def as_master(self, root, environment, args, data=None, timeout=600):
        return self.command(['runuser', '-u', USER, '--', root / 'bin/cdn-master', *args, '--conf', root / 'conf/app'],
                            env={'PATH': '/usr/sbin:/usr/bin:/sbin:/bin', **environment}, data=data, timeout=timeout,
                            cwd=root)

    def units(self, contents):
        for name, content in contents.items():
            generate.write(Path('/etc/systemd/system') / (name + '.service'), content, 0o644)
        self.command(['systemctl', 'daemon-reload'])

    def start(self):
        services = [name + '.service' for name in generate.UNITS]
        self.command(['systemctl', 'enable', *services])
        self.command(['systemctl', 'restart', *services])

    def healthy(self, admin_domain):
        """The admin portal answers on this machine and both services stay up."""
        context = ssl.create_default_context()
        # Liveness over loopback only; the certificate may be self-signed.
        context.check_hostname = False
        context.verify_mode = ssl.CERT_NONE
        for _ in range(90):
            try:
                with socket.create_connection(('127.0.0.1', 443), timeout=5) as raw, \
                        context.wrap_socket(raw, server_hostname=admin_domain) as stream:
                    stream.sendall(('GET /api/admin/v1/captcha HTTP/1.1\r\nHost: ' + admin_domain +
                                    '\r\nConnection: close\r\n\r\n').encode())
                    if stream.recv(64).split(b' ')[1:2] == [b'200']:
                        self.command(['systemctl', 'is-active', '--quiet', *[n + '.service' for n in generate.UNITS]])
                        return
            except (OSError, ValueError):
                pass
            time.sleep(1)
        raise ValueError('主控启动超时，请查看：journalctl -u cdn-master-api -u cdn-master-task')

    def resolves(self, name, ip):
        try:
            return ip in {item[4][0] for item in socket.getaddrinfo(name, 443, socket.AF_INET)}
        except OSError:
            return False

    def remove_units(self):
        directory = Path('/etc/systemd/system')
        services = [name + '.service' for name in generate.UNITS if (directory / (name + '.service')).exists()]
        if not services:
            return
        self.command(['systemctl', 'disable', '--now', *services])
        for service in services:
            (directory / service).unlink()
        self.command(['systemctl', 'daemon-reload'])

    # A purge stops the servers it configured, so a new installation finds the ports free.
    # An installation that stopped early may not have reached a component at all.
    def drop_database(self):
        if not Path('/usr/lib/postgresql/17/bin/psql').exists():
            return
        psql = ['runuser', '-u', 'postgres', '--', 'psql', '-d', 'postgres', '-v', 'ON_ERROR_STOP=1']
        self.command(['systemctl', 'start', 'postgresql.service'])
        sql = 'DROP DATABASE IF EXISTS cdn_master WITH (FORCE);\nDROP ROLE IF EXISTS cdn_master;\n'
        self.command(psql, data=sql.encode())
        others = self.command([*psql, '-Atc', "SELECT count(*) FROM pg_database WHERE datname NOT IN "
                              "('postgres', 'template0', 'template1')"]).decode().strip()
        if others == '0':
            self.command(['systemctl', 'disable', '--now', 'postgresql.service'])
        else:
            note('PostgreSQL 中还有其他数据库，服务保持运行。')

    def clear_redis(self, password):
        if not Path('/etc/redis/cdn-go.conf').exists():
            return
        for database in ('0', '1'):
            self.command(['redis-cli', '-n', database, 'FLUSHDB'],
                         env={'PATH': '/usr/bin:/bin', 'REDISCLI_AUTH': password})
        main, extra = Path('/etc/redis/redis.conf'), Path('/etc/redis/cdn-go.conf')
        content = main.read_text().replace('\ninclude ' + str(extra) + '\n', '')
        generate.write(main, content, 0o640)
        shutil.chown(main, 'redis', 'redis')
        extra.unlink()
        self.command(['systemctl', 'disable', '--now', 'redis-server.service'])

    def clear_elasticsearch(self, root, password):
        """Deletes by exact name: everything the master created carries the cdn- prefix."""
        base = Path('/etc/elasticsearch')
        original = base / 'elasticsearch.yml.cdn-go.orig'
        if not original.exists():
            return

        def call(method, path, body=None):
            try:
                return self.es_request(root, password, method, path, body)
            except urllib.error.HTTPError as error:
                if error.code == 404:
                    return {}
                raise
        call('DELETE', '/_security/api_key', {'username': 'cdn_master', 'realm_name': 'default_native'})
        for item in call('GET', '/_data_stream/cdn-*').get('data_streams', []):
            call('DELETE', '/_data_stream/' + item['name'])
        for item in call('GET', '/_cat/indices/cdn-*?format=json') or []:
            call('DELETE', '/' + item['index'])
        for item in call('GET', '/_index_template/cdn-*').get('index_templates', []):
            call('DELETE', '/_index_template/' + item['name'])
        for name in call('GET', '/_ilm/policy'):
            if name.startswith('cdn-'):
                call('DELETE', '/_ilm/policy/' + name)
        call('DELETE', '/_security/user/cdn_master')
        call('DELETE', '/_security/role/cdn_master')
        self.command(['systemctl', 'disable', '--now', 'elasticsearch.service'])
        os.replace(original, base / 'elasticsearch.yml')
        (base / 'jvm.options.d/cdn-go.options').unlink(missing_ok=True)
        shutil.rmtree(base / 'certs/cdn-go', ignore_errors=True)

    def remove_account(self):
        try:
            pwd.getpwnam(USER)
        except KeyError:
            return
        self.command(['userdel', USER])


def read_record(root):
    path = root / 'conf/install.json'
    return json.loads(path.read_text()) if path.exists() else None


def write_record(root, record):
    generate.write(root / 'conf/install.json', json.dumps(record, sort_keys=True, indent=1) + '\n', 0o600)


def ownership(root, host):
    for path in (root / 'conf/keys', root / 'conf/portal', root / 'data', root / 'logs'):
        for item in (path, *path.rglob('*')):
            host.own(item)
    host.own(root / 'conf/initial-admin.txt')
    for item in (root / 'conf/app', *(root / 'conf/app').iterdir()):
        host.own(item, 'root', USER)


def settings_of(options, record):
    """Parameters of this run; a resumed install must keep what certificates were made for."""
    master_ip = options.master_ip or (record or {}).get('master_ip')
    need(master_ip, '请用 --master-ip 指定主控公网 IPv4 地址')
    address = ipaddress.ip_address(master_ip)
    need(address.version == 4 and not address.is_unspecified and not address.is_loopback and not address.is_multicast,
         '--master-ip 必须是节点可以访问的 IPv4 地址')
    previous = record or {}
    external = bool(options.no_es) or previous.get('es_external', False)
    need(external or not (options.es_url or options.es_user or options.es_ca),
         '--es-url、--es-user、--es-ca 只能和 --no-es 一起使用')
    need(not (external and options.es_dir), '使用外部 Elasticsearch 时不需要 --es-dir')
    result = {
        'master_ip': str(address),
        'admin_domain': domain(options.admin_domain or previous.get('admin_domain') or 'admin.cdn-go.internal'),
        'user_domain': domain(options.user_domain or previous.get('user_domain') or 'user.cdn-go.internal'),
        'comm_port': options.comm_port or previous.get('comm_port') or 18443,
        'license_url': (options.license_url or previous.get('license_url') or '').rstrip('/'),
        'es_dir': '' if external else options.es_dir or previous.get('es_dir') or '/var/lib/elasticsearch',
        'es_external': external,
        'es_url': (options.es_url or previous.get('es_url') or '').rstrip('/'),
        'es_user': options.es_user or previous.get('es_user') or '',
        'pg_external': bool(options.pg_dsn) or previous.get('pg_external', False),
        'acme_email': options.acme_email or previous.get('acme_email') or '',
        'es_firewall': not external and not options.no_es_firewall and previous.get('es_firewall', True),
    }
    need(result['admin_domain'] != result['user_domain'], '管理端和用户端域名不能相同')
    need(1 <= result['comm_port'] <= 65535 and result['comm_port'] not in (80, 443, 9200), '节点通讯端口无效')
    need(re.fullmatch(r'https://[A-Za-z0-9.-]+(:[0-9]{1,5})?', result['license_url']), '缺少授权中心地址（--license-url）')
    if external:
        external_elasticsearch(result['es_url'], result['es_user'])
    else:
        es_dir = Path(result['es_dir'])
        need(es_dir.is_absolute() and re.fullmatch(r'/[A-Za-z0-9_./-]+', str(es_dir)) and '..' not in es_dir.parts
             and len(es_dir.parts) > 2, '--es-dir 必须是两级以上的绝对路径')
    result['pg_dsn'] = options.pg_dsn
    need(not result['pg_external'] or options.pg_dsn, '上次安装使用外部 PostgreSQL，请再次提供 --pg-dsn')
    if previous:
        for name in ('master_ip', 'admin_domain', 'user_domain', 'comm_port', 'es_dir', 'pg_external', 'es_firewall',
                     'es_external', 'es_url', 'es_user'):
            need(previous[name] == result[name],
                 '参数 ' + name + ' 与已有安装记录不一致；如需更换，请先执行 uninstall-master.sh --purge-data')
    return result


def external_elasticsearch(url, user):
    """The same forms the master accepts (pkg/esx); nodes must be able to reach the address too."""
    match = re.fullmatch(r'https://(\[[0-9a-fA-F:.]+\]|[A-Za-z0-9.-]+)(:[0-9]{1,5})?', url)
    need(match, '请用 --es-url 指定外部 Elasticsearch，格式 https://主机[:端口]')
    name = match.group(1).strip('[]').lower()
    try:
        local = ipaddress.ip_address(name).is_loopback
    except ValueError:
        local = name == 'localhost' or name.endswith('.localhost')
    need(not local, '--es-url 不能是本机回环地址：节点也要访问它')
    need(re.fullmatch(r'[^:\s]{1,128}', user), '请用 --es-user 指定外部 Elasticsearch 账号')


def external_access(options, root, record):
    """Certificate and password of an external cluster; a resumed install reuses the saved ones."""
    source = Path(options.es_ca) if options.es_ca else root / 'conf/keys/es-ca.crt'
    need((options.es_ca or record) and source.is_file(), '请用 --es-ca 指定签发外部 Elasticsearch 证书的 CA 文件（PEM）')
    ca = source.read_bytes()
    # The master hands this file to every node and refuses more than 128 KB (pkg/esx).
    need(b'-----BEGIN CERTIFICATE-----' in ca and len(ca) <= 128 << 10,
         '--es-ca 必须是不超过 128 KB 的 PEM 证书，不要用整个系统证书包')
    need(b'PRIVATE KEY' not in ca, '--es-ca 文件里有私钥，只提供证书')
    saved = root / 'conf/es-password'
    password = os.environ.pop('CDN_ES_PASSWORD', '')
    if not password and saved.is_file():
        password = saved.read_text()
    if not password:
        try:
            password = getpass.getpass('请输入外部 Elasticsearch 账号密码：')
        except (EOFError, OSError):
            password = ''
    need(password and len(password) <= 256 and password.isprintable(),
         '缺少外部 Elasticsearch 密码（按提示输入，或设置环境变量 CDN_ES_PASSWORD）')
    return source, ca, password


def install(options, host=None, root=ROOT):
    host = host or Host()
    release = Path(options.release_dir)
    need((release / 'bin/cdn-master').is_file() and (release / 'release-public.pem').is_file(), '发行目录不完整')
    record = read_record(root)
    if record and record.get('state') == 'installed':
        print('主控已经安装（版本 ' + record['version'] + '），不做任何改动。')
        return 0
    need(record is None or record.get('version') == options.ver,
         '存在另一个版本未完成或已卸载的安装（' + str((record or {}).get('version')) + '），请用同一版本继续或先彻底清理')
    # Taken before the record is rewritten: a normal uninstall keeps the database, account and license.
    kept = (record or {}).get('state') == 'uninstalled'
    settings = settings_of(options, record)
    local_es = not settings['es_external']
    if not local_es:
        # Before anything is installed or recorded, so a wrong address can simply be corrected.
        ca_file, settings['es_ca_pem'], es_password = external_access(options, root, record)
        note('检查外部 Elasticsearch ' + settings['es_url'])
        host.check_elasticsearch(settings['es_url'], ca_file, settings['es_user'], es_password)
        if settings['es_user'] == 'elastic':
            note('正在使用超级账号 elastic；建议改用只有所需权限的专用账号。')
    generate.directories(root)
    host.log = root / 'conf/install.log'
    record = {key: value for key, value in settings.items() if key not in ('pg_dsn', 'es_ca_pem')}
    record.update(version=options.ver, release_id=options.release_id, state='installing')
    write_record(root, record)

    step(3, '安装 PostgreSQL、Redis' + ('、Elasticsearch' if local_es else '') + '（从官方软件源下载，需要几分钟）')
    host.repositories(options.codename or read_system(), local_es)
    host.packages(settings['pg_external'], settings['es_firewall'], local_es)
    host.account()
    if local_es:
        note('Elasticsearch 按 Elastic License 2.0 等许可提供，本安装程序不修改、不重新打包。')

    step(4, '生成密钥和配置')
    secret = generate.passwords(root)
    if not local_es:
        generate.write(root / 'conf/es-password', es_password, 0o600)
        secret['es_external'] = es_password
    generate.keys(root, settings)
    fingerprints = generate.bootstrap_files(root, release / 'release-public.pem')
    acme = ''
    if not options.no_acme and all(host.resolves(settings[n], settings['master_ip']) for n in ('admin_domain', 'user_domain')):
        acme = generate.ACME_DIRECTORY
    settings['acme_directory'] = acme
    generate.configs(root, settings)
    environment = generate.environment(root, release, settings, secret)
    generate.write(root / 'conf/master.env', generate.environment_file(environment), 0o600)
    binary = root / 'bin/cdn-master'
    binary.unlink(missing_ok=True)
    binary.symlink_to(release / 'bin/cdn-master')
    ownership(root, host)
    if not settings['pg_external']:
        host.postgres(secret['database'])
    host.redis(secret['redis'])
    if settings['es_firewall']:
        host.firewall(root, release, settings['master_ip'])
    if local_es:
        host.elasticsearch(root, Path(settings['es_dir']), settings['master_ip'], secret['es_admin'])
        host.wait_elasticsearch(root, secret['es_admin'])
        host.es_request(root, secret['es_admin'], 'PUT', '/_security/role/cdn_master', generate.ES_ROLE)
        host.es_request(root, secret['es_admin'], 'PUT', '/_security/user/cdn_master',
                        {'password': secret['es_master'], 'roles': ['cdn_master'], 'full_name': 'cdn-go master'})

    step(5, '初始化数据库和日志索引')
    host.as_master(root, environment, ['migrate'])
    host.as_master(root, environment, ['es', 'init'])

    step(6, '管理员账号')
    if kept:
        note('账号 admin 沿用卸载前保留的数据：改过密码的用原密码，否则初始密码在 ' + str(root / 'conf/initial-admin.txt') + '。')
    else:
        note('账号 admin，随机初始密码写在 ' + str(root / 'conf/initial-admin.txt') + '，首次登录必须修改。')

    step(7, '门户证书')
    if acme:
        note('两个域名已解析到本机：启动后向 Let\'s Encrypt 申请证书并自动续期（即同意其服务条款）。')
        note('申请成功前使用自签证书；80 端口须能从公网访问。')
    else:
        note('使用自签证书，浏览器会提示不受信任。没有公网域名时用 hosts 或 SSH 隧道访问。')

    step(8, '启动服务')
    host.units(generate.units(root))
    host.start()
    host.healthy(settings['admin_domain'])
    activated = False
    code = os.environ.get('CDN_ACTIVATION_CODE', '').strip()
    if code:
        try:
            host.as_master(root, environment, ['license', 'activate'], data=code.encode(), timeout=60)
            activated = True
        except ValueError:
            note('激活失败（安装不受影响），请登录管理端在授权页面激活。')

    write_uninstaller(root, release)
    record.update(state='installed', installed_at=datetime.datetime.now(datetime.timezone.utc).strftime('%Y-%m-%dT%H:%M:%SZ'))
    write_record(root, record)
    step(9, '安装完成')
    print()
    print('管理端：https://' + settings['admin_domain'] + '/admin/')
    print('用户端：https://' + settings['user_domain'] + '/')
    print('初始密码文件（仅 root 可读）：' + str(root / 'conf/initial-admin.txt'))
    unchanged = kept and not code
    print('授权状态：' + ('已激活' if activated else
                       '沿用卸载前保留的数据，请登录管理端在授权页面查看' if unchanged else
                       '未激活，登录后在授权页面填写激活码'))
    print('节点安装用到的公开文件在 ' + str(root / 'conf/bootstrap') + '，SHA-256：')
    for name, value in fingerprints.items():
        print('  ' + name + '  ' + value)
    print('请在云安全组或防火墙放行 80、443、' + str(settings['comm_port']) + '。')
    if not local_es:
        print('日志库是外部 Elasticsearch ' + settings['es_url'] + '：节点须能访问它，访问限制在那一侧配置。')
    elif settings['es_firewall']:
        print('9200 端口由系统维护白名单：只放行本机和已接入节点的 IP（nftables 表 inet cdn_go_es）。')
        print('云安全组和本机其他防火墙（如 ufw）仍须允许节点访问 9200。')
    else:
        print('已选择不由系统管理防火墙：请自行限制 9200 端口只对节点 IP 开放。')
    return 0


def write_uninstaller(root, release):
    """A copy outside the release, so data can still be purged after the programs are gone."""
    target = root / 'conf/uninstall'
    target.mkdir(mode=0o700, exist_ok=True)
    for name in ('install.py', 'generate.py', 'es_firewall.py'):
        generate.write(target / name, (release / 'share' / name).read_bytes(), 0o700)
    generate.write(root / 'uninstall-master.sh',
                   '#!/bin/sh\nPYTHONDONTWRITEBYTECODE=1 exec python3 "' + str(target / 'install.py') + '" --uninstall "$@"\n',
                   0o700)


def uninstall(options, host=None, root=ROOT, confirm=input):
    host = host or Host()
    record = read_record(root)
    need(record is not None, '没有找到本安装程序的安装记录，不做任何删除')
    failures = []

    def attempt(what, action):
        try:
            action()
        except (OSError, ValueError, KeyError) as error:
            failures.append(what + '：' + str(error))

    if options.purge_data:
        print('将永久删除：')
        if record['pg_external']:
            print('  外部 PostgreSQL 中的数据不删除，请自行处理')
        else:
            print('  PostgreSQL 数据库和角色 cdn_master')
        if record.get('es_external'):
            print('  外部 Elasticsearch 中的数据、账号和节点 API Key 不删除，请自行处理')
        else:
            print('  Elasticsearch 中 cdn- 前缀的数据流、索引、模板、策略和 cdn_master 账号')
        print('  Redis 中本系统的队列和缓存')
        if record.get('es_firewall'):
            print('  9200 白名单规则')
        print('清理后停止并禁用本机的 PostgreSQL（没有其他数据库时）、Redis' +
              ('' if record.get('es_external') else '、Elasticsearch') + ' 服务，软件包保留。')
        print('  目录 ' + str(root) + ' 下的配置、密钥、数据和日志')
        if not options.yes:
            need(confirm('输入 DELETE 确认：') == 'DELETE', '未确认，没有删除任何内容')
    if record.get('state') != 'uninstalled':
        attempt('停止服务', host.remove_units)
        attempt('停止白名单更新', host.stop_firewall_requests)
    if options.purge_data:
        secret = None
        try:
            secret = generate.passwords(root)
        except (OSError, ValueError) as error:
            failures.append('读取密码文件：' + str(error))
        if not record['pg_external']:
            attempt('删除数据库', host.drop_database)
        if secret:
            if not record.get('es_external'):
                attempt('清理 Elasticsearch', lambda: host.clear_elasticsearch(root, secret['es_admin']))
            attempt('清理 Redis', lambda: host.clear_redis(secret['redis']))
        # Last, and only once Elasticsearch is off: until then the port stays protected.
        if record.get('es_firewall') and not failures:
            attempt('删除 9200 白名单', lambda: host.remove_firewall(root))
    if failures:
        # Keep keys and records so the same command can be run again.
        print('以下项目失败，配置和数据保留，处理后可重新执行：', file=sys.stderr)
        for failure in failures:
            print('  ' + failure, file=sys.stderr)
        return 1
    shutil.rmtree(root / 'bin', ignore_errors=True)
    shutil.rmtree(root / 'releases', ignore_errors=True)
    if not options.purge_data:
        record['state'] = 'uninstalled'
        write_record(root, record)
        print('主控已卸载。配置、密钥和数据保留在 ' + str(root) + '。')
        if record.get('es_firewall'):
            print('Elasticsearch 仍在运行，9200 白名单保持生效。')
        print('彻底清理：sh ' + str(root / 'uninstall-master.sh') + ' --purge-data')
        return 0
    attempt('删除账号', host.remove_account)
    for name in ('conf', 'data', 'logs', 'firewall'):
        shutil.rmtree(root / name, ignore_errors=True)
    (root / 'uninstall-master.sh').unlink(missing_ok=True)
    if root.is_dir() and not any(root.iterdir()):
        root.rmdir()
    print('主控和本安装的数据已删除。本机安装的软件包未卸载。')
    return 0


def parser():
    result = argparse.ArgumentParser(prog='install-master.sh', description='羽驿主控安装（§15.2）', allow_abbrev=False)
    result.add_argument('--ver', help='发行版本')
    result.add_argument('--license-url', help='授权中心地址')
    result.add_argument('--release-id', help='发行 ID')
    result.add_argument('--master-ip', help='主控公网 IPv4')
    result.add_argument('--admin-domain', help='管理端域名')
    result.add_argument('--user-domain', help='用户端域名')
    result.add_argument('--es-dir', help='Elasticsearch 数据目录，默认 /var/lib/elasticsearch')
    result.add_argument('--pg-dsn', default=os.environ.get('CDN_PG_DSN'), help='使用外部 PostgreSQL（也可用环境变量 CDN_PG_DSN）')
    result.add_argument('--comm-port', type=int, help='节点通讯端口，默认 18443')
    result.add_argument('--acme-email', help='证书到期通知邮箱')
    result.add_argument('--no-acme', action='store_true', help='不申请证书，使用自签证书')
    result.add_argument('--no-es', action='store_true', help='不在本机安装 Elasticsearch，使用外部集群')
    result.add_argument('--es-url', help='外部 Elasticsearch 地址 https://主机[:端口]，节点也要能访问')
    result.add_argument('--es-user', help='外部 Elasticsearch 账号；密码按提示输入或用环境变量 CDN_ES_PASSWORD')
    result.add_argument('--es-ca', help='签发外部 Elasticsearch 证书的 CA 文件（PEM）')
    result.add_argument('--no-es-firewall', action='store_true', help='不由系统管理 9200 端口的防火墙白名单')
    result.add_argument('--release-dir', help=argparse.SUPPRESS)
    result.add_argument('--codename', help=argparse.SUPPRESS)
    result.add_argument('--uninstall', action='store_true', help='卸载，保留配置和数据')
    result.add_argument('--purge-data', action='store_true', help='卸载并删除本安装的数据')
    result.add_argument('--yes', action='store_true', help='彻底清理时不再询问')
    return result


def main(argv=None):
    os.umask(0o022)
    options = parser().parse_args(argv)
    try:
        need(os.geteuid() == 0 and platform.system() == 'Linux', '请用 root 在 Linux 上执行')
        if options.uninstall:
            return uninstall(options)
        need(not options.purge_data, '--purge-data 只能和 --uninstall 一起使用')
        need(options.ver and options.release_id and options.release_dir, '请用授权中心下载页的命令执行 install-master.sh')
        return install(options)
    except (ValueError, OSError, subprocess.TimeoutExpired) as error:
        print('安装中止：' + str(error), file=sys.stderr)
        print('已生成的密钥和数据保留，修正问题后可重新执行同一命令。', file=sys.stderr)
        return 1


if __name__ == '__main__':
    sys.exit(main())
