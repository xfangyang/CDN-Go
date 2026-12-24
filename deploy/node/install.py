#!/usr/bin/env python3
"""M3-10 native installer. The standalone shell entry embeds this audited helper.

Only explicit test imports can inject a filesystem root or command runner.
Production CLI never offers a preflight bypass or arbitrary filesystem root.
"""
import argparse
import base64
import hashlib
import hmac
import fcntl
import ipaddress
import json
import os
from pathlib import Path, PurePosixPath
import re
import shutil
import socket
import ssl
import stat
import subprocess
import sys
import tarfile
import tempfile
import time
import platform
import errno
import urllib.error
import urllib.request
import uuid

ASSETS = {}  # Replaced by generate.py in the standalone script.
# U-053: maintenance snapshot is checked when shipping a release. New stable
# versions still need capability checks and their own certification evidence.
POLICY_AS_OF = "2026-10-24"
MINIMUMS = {"ubuntu": (22, 4), "debian": (12,), "rhel": (8,), "rocky": (8,),
            "almalinux": (8,), "ol": (8,), "centos": (9,), "fedora": (43,),
            "opensuse-leap": (16,)}
BASE = Path("/opt/cdn-go")
AGENT = BASE / "agent"
EDGE = BASE / "edge"
BEAT = BASE / "filebeat"
MANIFEST = AGENT / "install/ownership.json"
UNITS = Path("/etc/systemd/system")
ROTATION = Path("/etc/logrotate.d/cdn-go")
NAME = re.compile(r"[a-zA-Z0-9][a-zA-Z0-9._+-]{0,127}\Z")


class Failure(Exception):
    pass


def fail(code):
    raise Failure(code)


def say(text):
    """Progress for the person running the command; machine markers stay in English."""
    print(text, flush=True)


# 失败代码保持不变，便于排查；下面是给操作人看的说明。按前缀匹配。
HINTS = (
    ("NODE_ROOT_REQUIRED", "请用 root 账号执行。"),
    ("NODE_UNSUPPORTED_SYSTEM", "不支持这个操作系统或处理器架构。"),
    ("NODE_SYSTEM_VERSION_TOO_OLD", "操作系统版本太旧。"),
    ("NODE_PRERELEASE_SYSTEM", "不支持测试版操作系统。"),
    ("NODE_CENTOS_STREAM_REQUIRED", "CentOS 只支持 Stream 版本。"),
    ("NODE_GLIBC", "系统的 glibc 版本太旧（至少 2.28）。"),
    ("NODE_PYTHON", "Python 版本太旧（至少 3.9）。"),
    ("NODE_SYSTEMD_REQUIRED", "需要使用 systemd 的系统。"),
    ("NODE_MEMORY_TOO_SMALL", "内存不足，至少需要 1 GB。"),
    ("NODE_PREREQUISITE_MISSING", "缺少上面列出的命令，请先用系统包管理器安装。"),
    ("NODE_PORT_BUSY", "上面列出的端口已被占用，请先停掉占用它的程序。"),
    ("NODE_ALREADY_INSTALLED_USE_REPAIR", "这台机器已经装过节点；修复安装请使用 --repair。"),
    ("NODE_EXISTING_SERVICE", "系统里已有同名服务，请先卸载旧的节点。"),
    ("NODE_INSTALL_PARAMETERS_REQUIRED", "参数不全，请完整复制主控页面给出的安装命令。"),
    ("NODE_INSTALL_TOKEN_INVALID", "安装令牌不对，请从主控页面重新复制安装命令。"),
    ("NODE_MAIN_IPV4_INVALID", "节点主 IP 不是可用的 IPv4 地址。"),
    ("NODE_MASTER_URL_INVALID", "主控通信地址不正确。"),
    ("NODE_CA_FINGERPRINT_MISMATCH", "主控通信证书与指纹不一致，请重新复制证书和安装命令。"),
    ("NODE_DOWNLOAD_HTTP", "主控拒绝了下载，安装命令可能已过期或已被使用。"),
    ("NODE_DOWNLOAD_TLS_OR_NETWORK_FAILED", "连不上主控，请检查网络和主控通信端口。"),
    ("NODE_DOWNLOAD", "下载的文件不完整或不一致，请重新执行命令。"),
    ("NODE_SIGNATURE_INVALID", "安装包签名校验失败，请确认发布公钥是否正确。"),
    ("NODE_RELEASE_KEY_MISMATCH", "主控给出的组件签名与这把公钥对不上。请确认公钥是新的那把，并已用新私钥在主控重新发布节点组件。"),
    ("NODE_ROTATE_BINDING_CONFLICT", "主控上的组件版本与节点现有的不一致，请先完成升级再换公钥。"),
    ("NODE_ROTATE_PARAMETERS_INVALID", "换公钥只需要 --rotate-release-key 和 --release-public-key 两个参数。"),
    ("NODE_ROTATE_IDENTITY_REQUIRED", "这台机器还没有装好节点，不需要换公钥，直接安装即可。"),
    ("NODE_REPAIR_UPGRADE_PENDING", "还有没完成的升级，请等它结束后再试。"),
    ("NODE_UPGRADE_RECOVERY_REQUIRED", "还有没完成的升级，请先让节点完成恢复。"),
    ("NODE_UNCONFIRMED_USAGE", "还有没上报给主控的用量数据，请等节点上报完再清除。"),
    ("NODE_COMMAND_FAILED", "执行系统命令失败。"),
    ("NODE_UNINSTALL_PARTIAL", "部分内容没能删除，详情见上面的列表。"),
)


def explain(code, uninstalling=False):
    action = "卸载" if uninstalling else "安装"
    for prefix, hint in HINTS:
        if code.startswith(prefix):
            return action + "没有完成：" + hint
    return action + "没有完成，请把上面的错误代码发给管理员。"


def run(args, env=None):
    # Child output can contain credentials; only stable error codes reach logs.
    result = subprocess.run(args, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                            env=env, timeout=120, check=False)
    if result.returncode:
        fail("NODE_COMMAND_FAILED:" + Path(args[0]).name)
    return result.stdout


def read_json(path):
    return json.loads(private_read(path, 16 << 20))


def unsafe_component(info):
    """Links and world-writable entries never pass. Group write passes only on a root-owned directory of a
    system group: stock Ubuntu ships /var/log as root:syslog 0775, and the Agent accepts the same. / U-111"""
    if stat.S_ISLNK(info.st_mode) or info.st_mode & 0o002:
        return True
    if not info.st_mode & 0o020:
        return False
    return not (stat.S_ISDIR(info.st_mode) and info.st_uid == 0 and info.st_gid < 1000)


def safe_path(path):
    path = Path(path)
    if not path.is_absolute() or str(path) != os.path.normpath(path):
        fail("NODE_PATH_INVALID")
    current = Path("/")
    for part in path.parts[1:]:
        current /= part
        try:
            info = current.lstat()
        except FileNotFoundError:
            continue
        if unsafe_component(info):
            fail("NODE_PATH_UNSAFE")
    return path


def private_read(path, maximum=1 << 20):
    path = safe_path(path)
    info = path.lstat()
    if not stat.S_ISREG(info.st_mode) or stat.S_IMODE(info.st_mode) != 0o600 or info.st_size > maximum:
        fail("NODE_PRIVATE_FILE_UNSAFE")
    with path.open("rb") as f:
        actual = os.fstat(f.fileno())
        if (actual.st_dev, actual.st_ino) != (info.st_dev, info.st_ino):
            fail("NODE_FILE_CHANGED")
        return f.read(maximum + 1)


def atomic(path, content, mode=0o600):
    path = safe_path(path)
    path.parent.mkdir(parents=True, mode=0o700, exist_ok=True)
    safe_path(path.parent)
    fd, name = tempfile.mkstemp(prefix=".node-", dir=path.parent)
    try:
        with os.fdopen(fd, "wb") as f:
            f.write(content)
            os.fchmod(f.fileno(), mode)
            os.fsync(f.fileno())
        os.replace(name, path)
        fd = os.open(path.parent, os.O_RDONLY | os.O_DIRECTORY)
        try:
            os.fsync(fd)
        finally:
            os.close(fd)
    finally:
        if os.path.exists(name):
            os.unlink(name)


def checksum(path):
    h = hashlib.sha256()
    with Path(path).open("rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def supported(raw, architecture):
    """U-053 admission is not certification; ID_LIKE alone grants nothing."""
    fields = {}
    for line in raw.splitlines():
        if "=" in line:
            k, v = line.split("=", 1)
            fields[k] = v.strip().strip('"').strip("'")
    distro, version = fields.get("ID"), fields.get("VERSION_ID", "")
    if architecture != "x86_64" or distro not in MINIMUMS or not re.fullmatch(r"[0-9]+(?:\.[0-9]+)*", version):
        fail("NODE_UNSUPPORTED_SYSTEM")
    parts = tuple(map(int, version.split(".")))
    minimum = MINIMUMS[distro]
    if parts + (0,) * max(0, len(minimum) - len(parts)) < minimum:
        fail("NODE_SYSTEM_VERSION_TOO_OLD")
    description = fields.get("VERSION", "") + " " + fields.get("PRETTY_NAME", "")
    if re.search(r"beta|alpha|preview|prerelease|rawhide|testing|unstable|development|sid", description, re.I):
        fail("NODE_PRERELEASE_SYSTEM")
    if distro == "centos" and "stream" not in (fields.get("NAME", "") + description).lower():
        fail("NODE_CENTOS_STREAM_REQUIRED")
    return {"id": distro, "version": version, "policy_as_of": POLICY_AS_OF,
            "certification": "NOT_VERIFIED"}


def capabilities(libc, python, systemd, memory, tools, ports=()):
    """Pure policy seam used by fixtures; production probes supply real facts."""
    if libc[0] != "glibc" or not re.fullmatch(r"[0-9]+\.[0-9]+", libc[1]) or tuple(map(int, libc[1].split("."))) < (2, 28):
        fail("NODE_GLIBC_2_28_REQUIRED")
    if tuple(python[:2]) < (3, 9):
        fail("NODE_PYTHON_3_9_REQUIRED")
    if not systemd:
        fail("NODE_SYSTEMD_REQUIRED")
    if memory < 1 << 30:
        fail("NODE_MEMORY_TOO_SMALL")
    for tool in ("openssl", "systemctl", "logrotate", "ipset", "iptables", "ip6tables"):
        if not tools.get(tool):
            fail("NODE_PREREQUISITE_MISSING:" + tool)
    for port in ports:
        if port in (80, 443):
            fail("NODE_PORT_BUSY:" + str(port))


def preflight(repair=False):
    if os.geteuid() != 0:
        fail("NODE_ROOT_REQUIRED")
    facts = supported(Path("/etc/os-release").read_text(), os.uname().machine)
    memory = re.search(r"^MemTotal:\s+(\d+) kB$", Path("/proc/meminfo").read_text(), re.M)
    capabilities(platform.libc_ver(), sys.version_info, Path("/run/systemd/system").is_dir(),
                 int(memory[1]) * 1024 if memory else 0,
                 {x: shutil.which(x) for x in ("openssl", "systemctl", "logrotate", "ipset", "iptables", "ip6tables")})
    facts["systemd_version"] = run(["systemctl", "show", "--property=Version", "--value"]).decode().strip()
    facts["glibc"] = platform.libc_ver()[1]
    facts["python"] = platform.python_version()
    facts["kernel"] = os.uname().release
    run(["ipset", "list", "-name"])
    # Prove Ed25519 support, not an assumed version string. Test key has no trust role.
    with tempfile.TemporaryDirectory(prefix="cdn-node-capability-") as directory:
        directory = Path(directory)
        run(["openssl", "genpkey", "-algorithm", "ED25519", "-out", str(directory / "key")])
        run(["openssl", "pkey", "-in", str(directory / "key"), "-pubout", "-out", str(directory / "public")])
        (directory / "data").write_bytes(b"M3-10 capability probe")
        run(["openssl", "pkeyutl", "-sign", "-inkey", str(directory / "key"), "-rawin", "-in", str(directory / "data"), "-out", str(directory / "sig")])
        run(["openssl", "pkeyutl", "-verify", "-pubin", "-inkey", str(directory / "public"), "-rawin", "-in", str(directory / "data"), "-sigfile", str(directory / "sig")])
    if not repair:
        for family, host in ((socket.AF_INET, "0.0.0.0"), (socket.AF_INET6, "::")):
            for port in (80, 443):
                try:
                    probe = socket.socket(family)
                except OSError as error:
                    if family == socket.AF_INET6 and error.errno in (errno.EAFNOSUPPORT, errno.EPROTONOSUPPORT):
                        continue  # IPv4-only hosts do not have an IPv6 listener to collide with.
                    raise
                with probe:
                    if family == socket.AF_INET6:
                        probe.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_V6ONLY, 1)
                    try:
                        probe.bind((host, port))
                    except OSError:
                        fail("NODE_PORT_BUSY:" + str(port))
    return facts


def filesystem_capabilities(directory):
    """Probe the actual install filesystem without changing pre-existing data."""
    with tempfile.TemporaryDirectory(prefix=".preflight-", dir=directory) as work:
        work = Path(work)
        atomic(work / "probe", b"M3-10 filesystem capability probe")
        atomic(work / "probe", b"M3-10 atomic replacement")
        with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as probe:
            probe.bind(str(work / "probe.sock"))
            os.chmod(work / "probe.sock", 0o600)
        with (work / "lock").open("w+b") as file:
            os.fchmod(file.fileno(), 0o600)
            fcntl.flock(file, fcntl.LOCK_EX | fcntl.LOCK_NB)


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        fail("NODE_REDIRECT_REJECTED")


class Channel:
    def __init__(self, url, ca, fingerprint, token="", identity=None, credential=None):
        from urllib.parse import urlsplit
        parts = urlsplit(url)
        if parts.scheme != "https" or not parts.hostname or parts.username or parts.password or parts.query or parts.fragment or parts.path not in ("", "/"):
            fail("NODE_MASTER_URL_INVALID")
        der = ssl.PEM_cert_to_DER_cert(private_read(ca).decode())
        if hashlib.sha256(der).hexdigest() != fingerprint:
            fail("NODE_CA_FINGERPRINT_MISMATCH")
        self.url = url.rstrip("/")
        self.token, self.identity, self.credential = token, identity, credential
        context = ssl.create_default_context(cafile=str(ca))
        context.minimum_version = ssl.TLSVersion.TLSv1_2
        self.opener = urllib.request.build_opener(urllib.request.ProxyHandler({}),
                          NoRedirect(), urllib.request.HTTPSHandler(context=context))

    def get(self, path, offset=0):
        headers = {}
        if self.token:
            headers["Authorization"] = "Bearer " + self.token
        else:
            timestamp, nonce = str(int(time.time())), uuid.uuid4().hex
            message = "\n".join(["GET", path, timestamp, nonce, hashlib.sha256(b"").hexdigest()])
            headers = {"X-Node-Id": str(self.identity["node_id"]), "X-Timestamp": timestamp,
                       "X-Nonce": nonce, "X-Signature": hmac.new(self.credential, message.encode(), hashlib.sha256).hexdigest()}
        if offset:
            headers["Range"] = "bytes=" + str(offset) + "-"
        try:
            return self.opener.open(urllib.request.Request(self.url + path, headers=headers), timeout=30)
        except urllib.error.HTTPError as e:
            if e.code == 416 and offset:
                return e
            fail("NODE_DOWNLOAD_HTTP:" + str(e.code))
        except urllib.error.URLError:
            fail("NODE_DOWNLOAD_TLS_OR_NETWORK_FAILED")

    def bindings(self):
        with self.get("/agent/v1/installation") as response:
            raw = response.read((1 << 20) + 1)
        if len(raw) > 1 << 20:
            fail("NODE_METADATA_TOO_LARGE")
        value = json.loads(raw)
        if value.get("upgrade_pending"):
            fail("NODE_REPAIR_UPGRADE_PENDING")
        rows = value.get("components", [])
        if len(rows) != 3 or {r["component"] for r in rows} != {"agent", "openresty", "filebeat"}:
            fail("NODE_COMPONENTS_INVALID")
        return rows


def verify_binding(binding, public_key):
    if not NAME.fullmatch(binding["name"]) or not NAME.fullmatch(binding["version"]):
        fail("NODE_COMPONENT_NAME_INVALID")
    raw = base64.b64decode(binding["manifest"], validate=True)
    if len(raw) > 32768:
        fail("NODE_MANIFEST_TOO_LARGE")
    manifest = json.loads(raw)
    canonical = json.dumps(manifest, ensure_ascii=False, separators=(",", ":"), sort_keys=True).encode()
    if raw != canonical or hashlib.sha256(raw).hexdigest() != binding["manifest_sha256"]:
        fail("NODE_MANIFEST_DIGEST_INVALID")
    signature = binding["signature"]
    sig = base64.urlsafe_b64decode(signature + "=" * (-len(signature) % 4))
    if len(sig) != 64 or base64.urlsafe_b64encode(sig).rstrip(b"=").decode() != signature:
        fail("NODE_SIGNATURE_INVALID")
    if binding.get("component") not in ("agent", "openresty", "filebeat") or not re.fullmatch(r"[0-9a-f]{64}", binding["sha256"]):
        fail("NODE_COMPONENT_INVALID")
    if set(manifest) != {"schema", "version", "channel", "published_at", "minimum_upgrade_version", "files"} or manifest["channel"] not in ("trial", "stable") or not NAME.fullmatch(manifest["minimum_upgrade_version"]):
        fail("NODE_MANIFEST_SCHEMA_INVALID")
    if not 1 <= len(manifest["files"]) <= 32:
        fail("NODE_MANIFEST_SCHEMA_INVALID")
    names = set()
    for item in manifest["files"]:
        if set(item) != {"name", "sha256", "size"} or not NAME.fullmatch(item["name"]) or item["name"] in names or not re.fullmatch(r"[0-9a-f]{64}", item["sha256"]) or type(item["size"]) is not int or item["size"] <= 0:
            fail("NODE_MANIFEST_FILE_INVALID")
        names.add(item["name"])
    expected = {"name": binding["name"], "sha256": binding["sha256"], "size": int(binding["size"])}
    if manifest.get("schema") != "v1" or manifest.get("version") != binding["version"] or expected not in manifest.get("files", []):
        fail("NODE_MANIFEST_FILE_INVALID")
    if not 0 < expected["size"] <= 8 << 30:
        fail("NODE_ARTIFACT_SIZE_INVALID")
    with tempfile.TemporaryDirectory(prefix="cdn-node-verify-") as directory:
        proof, data = Path(directory) / "sig", Path(directory) / "data"
        proof.write_bytes(sig)
        data.write_bytes(b"cdn-go-release-manifest-v1\n" + raw)
        run(["openssl", "pkeyutl", "-verify", "-pubin", "-inkey", str(public_key), "-rawin", "-sigfile", str(proof), "-in", str(data)])


def fetch(channel, binding, cache, public_key):
    verify_binding(binding, public_key)
    path = cache / binding["sha256"]
    safe_path(path)
    if path.exists() and path.is_file() and path.stat().st_size == int(binding["size"]) and checksum(path) == binding["sha256"]:
        return path
    path.parent.mkdir(parents=True, mode=0o700, exist_ok=True)
    temporary = path.with_suffix(".partial")
    safe_path(temporary)
    offset = 0
    if temporary.exists():
        info = safe_path(temporary).lstat()
        if not stat.S_ISREG(info.st_mode) or stat.S_IMODE(info.st_mode) != 0o600:
            fail("NODE_PARTIAL_FILE_UNSAFE")
        offset = temporary.stat().st_size
        if offset > int(binding["size"]):
            fail("NODE_PARTIAL_TOO_LARGE")
    total = int(binding["size"])
    say("      下载 %s %s（%.1f MB）" % (binding.get("component", binding["name"]), binding.get("version", ""), total / 1048576))
    with channel.get("/agent/v1/artifacts/" + binding["name"], offset) as response:
        if response.headers.get("X-Release-Signature") != binding["signature"]:
            fail("NODE_DOWNLOAD_BINDING_CHANGED")
        status = response.status
        if status == 200:
            offset = 0
        elif status == 206:
            expected = "bytes " + str(offset) + "-" + str(int(binding["size"]) - 1) + "/" + str(binding["size"])
            if response.headers.get("Content-Range") != expected:
                fail("NODE_DOWNLOAD_RANGE_INVALID")
        elif status != 416 or offset != int(binding["size"]):
            fail("NODE_DOWNLOAD_RANGE_INVALID")
        with temporary.open("ab" if offset else "wb") as output:
            os.fchmod(output.fileno(), 0o600)
            size = offset
            reported = size * 5 // total if total else 0
            if status != 416:
                while chunk := response.read(1 << 20):
                    size += len(chunk)
                    if size > int(binding["size"]):
                        fail("NODE_DOWNLOAD_TOO_LARGE")
                    output.write(chunk)
                    if total >= 4 << 20 and size * 5 // total > reported:
                        reported = size * 5 // total
                        say("        %d%%（%.1f MB）" % (size * 100 // total, size / 1048576))
            output.flush()
            os.fsync(output.fileno())
    if size != int(binding["size"]) or checksum(temporary) != binding["sha256"]:
        temporary.unlink()
        fail("NODE_DOWNLOAD_DIGEST_INVALID")
    os.replace(temporary, path)
    return path


def extract(archive, destination):
    """Reject devices/traversal/link escape before extraction; bounded total size."""
    with tarfile.open(archive, "r:gz") as package:
        members = package.getmembers()
        total = 0
        seen = set()
        for item in members:
            p = PurePosixPath(item.name)
            if p.is_absolute() or ".." in p.parts or item.name in seen or not (item.isfile() or item.isdir() or item.issym()):
                fail("NODE_ARCHIVE_UNSAFE")
            if item.issym():
                target = os.path.normpath(str(p.parent / item.linkname))
                if item.linkname.startswith("/") or target.startswith("../") or target == "..":
                    fail("NODE_ARCHIVE_LINK_ESCAPE")
            seen.add(item.name)
            total += item.size
            if total > 16 << 30 or len(members) > 100000:
                fail("NODE_ARCHIVE_TOO_LARGE")
        for item in members:
            if item.issym():
                continue
            target = safe_path(destination / item.name)
            if item.isdir():
                target.mkdir(parents=True, mode=0o700, exist_ok=True)
            else:
                with package.extractfile(item) as source:
                    atomic(target, source.read(), 0o700 if item.mode & 0o111 else 0o600)
        # Links are created last, and can point only at a regular extracted file.
        for item in members:
            if item.issym():
                link = destination / item.name
                target = safe_path(Path(os.path.normpath(link.parent / item.linkname)))
                if not target.is_file():
                    fail("NODE_ARCHIVE_LINK_TARGET_INVALID")
                link.symlink_to(item.linkname)


def same_resource(path, entry):
    try:
        path = Path(path)
        safe_path(path.parent)
        info = path.lstat()
    except FileNotFoundError:
        return False
    return (info.st_dev == entry["device"] and info.st_ino == entry["inode"] and
            (not stat.S_ISLNK(info.st_mode) or entry.get("target") == os.readlink(path)))


def normalized(rows):
    if len(rows) != 3 or {x.get("component") for x in rows} != {"agent", "openresty", "filebeat"}:
        fail("NODE_COMPONENTS_INVALID")
    result = []
    for row in rows:
        row = dict(row)
        row["size"] = int(row["size"])
        result.append(row)
    return sorted(result, key=lambda row: row["component"])


class Installation:
    def __init__(self):
        self.journal = read_json(MANIFEST) if MANIFEST.exists() else {
            "schema": 1, "owner": str(uuid.uuid4()), "phase": "PREPARING", "files": {},
            "directories": {}, "bindings": []}
        if self.journal.get("schema") != 1 or str(uuid.UUID(self.journal["owner"])) != self.journal["owner"]:
            fail("NODE_INSTALL_JOURNAL_INVALID")
        self.journal.setdefault("directories", {})

    def save(self, merge=False):
        lock = safe_path(Path(str(MANIFEST) + ".lock"))
        lock.parent.mkdir(parents=True, mode=0o700, exist_ok=True)
        if lock.exists():
            info = lock.lstat()
            if not stat.S_ISREG(info.st_mode) or stat.S_IMODE(info.st_mode) != 0o600 or info.st_size != 0:
                fail("NODE_INSTALL_LOCK_UNSAFE")
            prior = self.journal["files"].get(str(lock))
            if prior and not same_resource(lock, prior):
                fail("NODE_INSTALL_LOCK_CHANGED")
        with lock.open("a+b") as file:
            os.fchmod(file.fileno(), 0o600)
            fcntl.flock(file, fcntl.LOCK_EX)
            if merge and MANIFEST.exists():
                latest = read_json(MANIFEST)
                for field in ("files", "directories"):
                    self.journal[field].update(latest.get(field, {}))
                for field, value in latest.items():
                    self.journal.setdefault(field, value)
            info = os.fstat(file.fileno())
            self.journal["files"][str(lock)] = {"device": info.st_dev, "inode": info.st_ino, "retain": True}
            atomic(MANIFEST, json.dumps(self.journal, sort_keys=True).encode())

    def mkdir(self, path):
        missing = []
        current = safe_path(path)
        while not current.exists():
            missing.append(current)
            current = current.parent
        for directory in reversed(missing):
            directory.mkdir(mode=0o700)
            info = directory.lstat()
            self.journal["directories"][str(directory)] = {"device": info.st_dev, "inode": info.st_ino, "retain": True}
        self.save()

    def remember(self, path, retain=False):
        path = safe_path(path)
        info = path.lstat()
        if not stat.S_ISREG(info.st_mode):
            fail("NODE_OWNERSHIP_FILE_INVALID")
        self.journal["files"][str(path)] = {"sha256": checksum(path), "device": info.st_dev,
            "inode": info.st_ino, "retain": retain}
        self.save()

    def write(self, path, content, retain=False, mode=0o600):
        path = safe_path(path)
        if path.exists():
            record = self.journal["files"].get(str(path))
            if not record or not same_resource(path, record):
                fail("NODE_EXISTING_FILE_NOT_OWNED")
        self.mkdir(path.parent)
        atomic(path, content, mode)
        self.remember(path, retain)

    def publish_tree(self, source, target):
        for path in sorted(source.rglob("*")):
            if path.is_symlink():
                continue  # The service calls real binaries; never publish archive aliases.
            if path.is_file():
                self.write(target / path.relative_to(source), path.read_bytes(), mode=0o700 if path.stat().st_mode & 0o111 else 0o600)

    def stop_services(self):
        for unit in ("cdn-agent.service", "cdn-filebeat.service", "cdn-edge.service"):
            if str(UNITS / unit) in self.journal["files"]:
                run(["systemctl", "stop", unit])
        # A service could have atomically saved runtime records during the stop.
        self.journal = read_json(MANIFEST)

    def install(self, args):
        identity_path = AGENT / "state/identity.json"
        components = AGENT / "install/components.json"
        cache = AGENT / "install/artifacts"
        say("[2/6] " + ("核对已有节点信息" if args.repair else "连接主控并核对安装信息"))
        if args.repair:
            if getattr(args, "token_file", None) or getattr(args, "_token", "") or args.master or args.main_ip or args.ca_file or args.ca_sha256 or args.release_public_key:
                fail("NODE_REPAIR_REJECTS_NEW_PARAMETERS")
            if not identity_path.exists() or not components.exists():
                fail("NODE_REPAIR_IDENTITY_REQUIRED")
            cfg = read_json(AGENT / "conf/agent.yaml")
            identity = read_json(identity_path)
            active = AGENT / "upgrades/active.json"
            if active.exists() and read_json(active).get("phase") != "DONE":
                fail("NODE_REPAIR_UPGRADE_PENDING")
            bindings = normalized(read_json(components))
            public = Path(cfg["release_public_key_file"])
            for binding in bindings:
                verify_binding(binding, public)
            was_pending = not int(identity["node_id"])
            if was_pending:
                self.stop_services()
                self.journal["bindings"] = bindings
                self.save()
                if not self.registration_programs_intact(cfg, bindings):
                    # Filebeat is not needed to replay the original registration.
                    self.restore_cached(cfg, components=("agent", "openresty"))
                run([str(AGENT / "bin/cdn-agent"), "--register-only", "--repair"])
                identity = read_json(identity_path)
            # Reconcile the confirmed binding even when every artifact is cached;
            # local preference saves downloads, not the control-plane consistency check.
            channel = Channel(cfg["master_url"], cfg["ca_file"], cfg["ca_sha256"],
                              identity=identity, credential=private_read(AGENT / "conf/credential", 32))
            if normalized(channel.bindings()) != bindings:
                fail("NODE_REPAIR_BINDING_CONFLICT")
            if not was_pending:
                self.stop_services()
            # Recheck after quiescing the Agent before replacing any program.
            if active.exists() and read_json(active).get("phase") != "DONE":
                fail("NODE_REPAIR_UPGRADE_PENDING")
            self.journal["bindings"] = bindings
            self.save()
        else:
            if identity_path.exists():
                fail("NODE_ALREADY_INSTALLED_USE_REPAIR")
            for unit in ("cdn-agent", "cdn-edge", "cdn-filebeat"):
                loaded = run(["systemctl", "show", unit + ".service", "--property=LoadState", "--value"]).strip()
                if loaded != b"not-found":
                    fail("NODE_EXISTING_SERVICE")
            if not all((args.master, args.ca_file, args.ca_sha256, args.release_public_key, args.main_ip, getattr(args, "_token", ""))):
                fail("NODE_INSTALL_PARAMETERS_REQUIRED")
            ip = ipaddress.IPv4Address(args.main_ip)
            if ip.is_loopback or ip.is_link_local or ip.is_unspecified or ip.is_multicast or str(ip) == "255.255.255.255":
                fail("NODE_MAIN_IPV4_INVALID")
            token = args._token
            args._token = ""
            if not re.fullmatch(r"[A-Za-z0-9_-]{43}", token):
                fail("NODE_INSTALL_TOKEN_INVALID")
            fingerprint = hashlib.sha256(token.encode()).hexdigest()
            if self.journal.get("token_hash", fingerprint) != fingerprint:
                fail("NODE_INTERRUPTED_INSTALL_TOKEN_CHANGED")
            channel = Channel(args.master, args.ca_file, args.ca_sha256, token=token)
            bindings = normalized(channel.bindings())
            if self.journal["bindings"] and normalized(self.journal["bindings"]) != bindings:
                fail("NODE_INTERRUPTED_INSTALL_BINDING_CHANGED")
            public = safe_path(args.release_public_key)
            for binding in bindings:
                verify_binding(binding, public)
            cfg = {"master_url": args.master, "main_ip": str(ip), "ca_file": str(AGENT / "conf/communication-ca.pem"),
                   "ca_sha256": args.ca_sha256, "root": str(AGENT), "edge_root": str(EDGE),
                   "openresty_binary": str(EDGE / "runtime/nginx/sbin/nginx"),
                   "release_public_key_file": str(AGENT / "conf/release-public.pem"),
                   "release_version": next(x["version"] for x in bindings if x["component"] == "agent"),
                   "filebeat_root": str(BEAT), "managed_services": True}
            if (AGENT / "conf/agent.yaml").exists() and read_json(AGENT / "conf/agent.yaml") != cfg:
                fail("NODE_INTERRUPTED_INSTALL_CONFIG_CHANGED")
            self.journal["token_hash"] = fingerprint
            self.journal["bindings"] = bindings
            self.save()
        say("[3/6] 下载节点组件")
        self.mkdir(cache)
        for binding in bindings:
            if not self.cached(binding):
                if channel is None:
                    fail("NODE_REPAIR_EXACT_ARTIFACT_REQUIRED")
                fetch(channel, binding, cache, public)
            self.remember(cache / binding["sha256"], True)
        if not args.repair:
            self.write(AGENT / "conf/communication-ca.pem", private_read(args.ca_file), True)
            self.write(AGENT / "conf/release-public.pem", Path(public).read_bytes(), True)
            self.write(AGENT / "conf/agent.yaml", json.dumps(cfg).encode(), True)
            self.write(components, json.dumps(bindings).encode(), True)
        say("[4/6] 安装程序文件")
        self.restore_cached(cfg)
        self.mkdir(BEAT / "data")
        self.mkdir(BEAT / "logs")
        if not args.repair:
            environment = os.environ.copy()
            environment["CDN_AGENT_INSTALL_TOKEN"] = token
            run([str(AGENT / "bin/cdn-agent"), "--prepare-only"], env=environment)
            environment.pop("CDN_AGENT_INSTALL_TOKEN")
            token = ""
        say("[5/6] 向主控登记节点")
        run([str(AGENT / "bin/cdn-agent"), "--register-only", "--repair"])
        self.journal = read_json(MANIFEST)
        say("[6/6] 写入系统服务并启动")
        for name in ("cdn-agent.service", "cdn-edge.service", "cdn-filebeat.service"):
            self.write(UNITS / name, ASSETS[name].encode())
        self.write(AGENT / "bin/uninstall.sh", ASSETS["uninstall.sh"].encode(), mode=0o700)
        self.write(ROTATION, ASSETS["cdn-go.logrotate"].encode())
        run(["systemctl", "daemon-reload"])
        for name in ("cdn-agent.service", "cdn-edge.service", "cdn-filebeat.service"):
            run(["systemctl", "enable", name])
        run(["systemctl", "start", "cdn-agent.service"])
        self.journal = read_json(MANIFEST)
        self.journal["phase"] = "INSTALLED"
        self.save(merge=True)
        # A repaired node that already applied a configuration was initialized before.
        if args.repair and int(read_json(identity_path).get("applied_version", 0)):
            say("修复完成。节点沿用已下发的配置，不需要重新初始化。")
            print("NODE_REPAIR_COMPLETE; registration confirmed; configuration retained")
        else:
            say("安装完成。请到主控“节点管理”里对这台节点点“初始化”。")
            print("NODE_INSTALLATION_READY; registration confirmed; initialization required")

    def rotate_release_key(self, key_path):
        """Trust a new release public key on an installed node. Only signatures may
        change: the master must sign exactly the components already installed. The
        operator brings the key file, exactly as for a first installation. / R-NODE-08"""
        identity_path, components = AGENT / "state/identity.json", AGENT / "install/components.json"
        if not identity_path.exists() or not components.exists() or not int(read_json(identity_path)["node_id"]):
            fail("NODE_ROTATE_IDENTITY_REQUIRED")
        active = AGENT / "upgrades/active.json"
        if active.exists() and read_json(active).get("phase") != "DONE":
            fail("NODE_REPAIR_UPGRADE_PENDING")
        say("[1/3] 读取新公钥和现有组件记录")
        public = safe_path(key_path)
        content = public.read_bytes()
        if not 0 < len(content) <= 16384:
            fail("NODE_RELEASE_KEY_MISMATCH")
        cfg = read_json(AGENT / "conf/agent.yaml")
        channel = Channel(cfg["master_url"], cfg["ca_file"], cfg["ca_sha256"],
                          identity=read_json(identity_path), credential=private_read(AGENT / "conf/credential", 32))
        say("[2/3] 从主控取组件签名，用新公钥核对")
        fresh, current = normalized(channel.bindings()), normalized(read_json(components))
        for binding in fresh:
            try:
                verify_binding(binding, public)
            except (Failure, OSError, ValueError, KeyError):
                fail("NODE_RELEASE_KEY_MISMATCH")
        signed = lambda rows: [(r["component"], r["version"], r["sha256"], r["size"]) for r in rows]
        if signed(fresh) != signed(current):
            fail("NODE_ROTATE_BINDING_CONFLICT")
        say("[3/3] 写入新公钥并重启节点服务")
        self.write(AGENT / "conf/release-public.pem", content, True)
        self.write(components, json.dumps(fresh).encode(), True)
        self.journal["bindings"] = fresh
        self.save()
        run(["systemctl", "restart", "cdn-agent.service"])
        say("发布公钥已更换。")
        print("NODE_RELEASE_KEY_ROTATED")

    def cached(self, binding):
        path = AGENT / "install/artifacts" / binding["sha256"]
        return path.exists() and safe_path(path).is_file() and path.stat().st_size == int(binding["size"]) and checksum(path) == binding["sha256"]

    def registration_programs_intact(self, cfg, bindings):
        agent = next(row for row in bindings if row["component"] == "agent")
        program = safe_path(AGENT / "bin/cdn-agent")
        if not program.exists() or not program.is_file() or program.stat().st_size != int(agent["size"]) or checksum(program) != agent["sha256"]:
            return False
        # An original extraction receipt is an installation record, not a program's
        # self-reported version. Check every recorded runtime file before replay.
        runtime = str(EDGE / "runtime") + "/"
        records = [(path, row) for path, row in self.journal["files"].items() if path.startswith(runtime)]
        if not records or not any(path == cfg["openresty_binary"] for path, _ in records):
            return False
        return all(same_resource(path, row) and row.get("sha256") == checksum(path) for path, row in records)

    def restore_cached(self, cfg, components=("agent", "openresty", "filebeat")):
        public = Path(cfg["release_public_key_file"])
        for binding in self.journal["bindings"]:
            if binding["component"] not in components:
                continue
            verify_binding(binding, public)
            archive = AGENT / "install/artifacts" / binding["sha256"]
            if not archive.is_file() or archive.stat().st_size != int(binding["size"]) or checksum(archive) != binding["sha256"]:
                fail("NODE_REPAIR_EXACT_ARTIFACT_REQUIRED")
            if binding["component"] == "agent":
                self.write(AGENT / "bin/cdn-agent", archive.read_bytes(), mode=0o700)
                actual = run([str(AGENT / "bin/cdn-agent"), "--version"]).decode().strip()
                if actual != binding["version"]:
                    fail("NODE_AGENT_VERSION_MISMATCH")
                continue
            with tempfile.TemporaryDirectory(prefix="cdn-node-extract-", dir=AGENT / "install") as directory:
                extract(archive, Path(directory))
                if binding["component"] == "openresty":
                    self.publish_tree(Path(directory) / "cdn-openresty", EDGE / "runtime")
                else:
                    roots = list(Path(directory).glob("filebeat-*-linux-x86_64"))
                    if len(roots) != 1:
                        fail("NODE_FILEBEAT_ARCHIVE_LAYOUT_INVALID")
                    self.write(BEAT / "bin/filebeat", (roots[0] / "filebeat").read_bytes(), mode=0o700)
                    self.publish_tree(roots[0] / "module", BEAT / "module")
                    for name in ("LICENSE.txt", "NOTICE.txt", "fields.yml"):
                        self.write(BEAT / name, (roots[0] / name).read_bytes())
        run([cfg["openresty_binary"], "-V"])
        if "filebeat" in components:
            version = run([str(BEAT / "bin/filebeat"), "version"]).decode().strip()
            if not re.match(r"^filebeat version [0-9]+\.[0-9]+\.[0-9]+(?:\s|$)", version):
                fail("NODE_FILEBEAT_VERSION_INVALID")


def master_guard():
    if (BASE / "bin/cdn-master").exists() or (BASE / "conf/server.yaml").exists():
        fail("NODE_MASTER_INSTALLED")
    for name in ("cdn-master-api.service", "cdn-master-task.service"):
        loaded = run(["systemctl", "show", name, "--property=LoadState", "--value"]).strip()
        if loaded != b"not-found":
            fail("NODE_MASTER_INSTALLED")


def purge_guard(now=None, verified=False):
    """U-044 expiry is minute end + 24h, never installation/retry time."""
    now = time.time() if now is None else now
    directory = AGENT / "usage-spool"
    if not directory.exists():
        return
    for path in safe_path(directory).iterdir():
        if path.name == "expired.jsonl":
            continue
        match = re.fullmatch(r"([1-9][0-9]*)-(site|stream)\.json", path.name)
        if not match:
            fail("NODE_USAGE_SPOOL_UNPROVEN")
        batch = json.loads(private_read(path, 64 << 20))
        minute = int(match[1])
        if minute % 60 or batch.get("minute") != minute or batch.get("kind") != match[2]:
            fail("NODE_USAGE_SPOOL_CORRUPT")
        cursor, rows = batch.get("cursor"), batch.get("rows", [])
        if type(cursor) is not int or cursor < 0 or cursor > len(rows):
            fail("NODE_USAGE_SPOOL_CORRUPT")
        if now < minute + 60 + 24 * 3600 and (not batch.get("expired") and (cursor < len(rows) or not batch.get("released"))):
            fail("NODE_UNCONFIRMED_USAGE_BLOCKS_PURGE")

    if verified:
        bindings = normalized(read_json(AGENT / "install/components.json"))
        binding = next(row for row in bindings if row["component"] == "agent")
        verify_binding(binding, AGENT / "conf/release-public.pem")
        binary = safe_path(AGENT / "install/artifacts" / binding["sha256"])
        if not binary.is_file() or binary.stat().st_size != int(binding["size"]) or checksum(binary) != binding["sha256"]:
            fail("NODE_PURGE_VERIFIER_UNAVAILABLE")
        fd, name = tempfile.mkstemp(prefix=".purge-verifier-", dir=MANIFEST.parent)
        try:
            with os.fdopen(fd, "wb") as out, binary.open("rb") as source:
                shutil.copyfileobj(source, out)
                os.fchmod(out.fileno(), 0o700)
                out.flush()
                os.fsync(out.fileno())
            if checksum(name) != binding["sha256"]:
                fail("NODE_PURGE_VERIFIER_CHANGED")
            # Uses Go's authoritative decoder/checksum, not a second billing parser.
            run([name, "--purge-check"])
        finally:
            Path(name).unlink(missing_ok=True)


def adopt_filebeat_registry(installation):
    """Recognize only the bound 9.5.4 registry format in an owned data root.

    Unknown names, malformed records and unrelated files stay unowned. This
    function runs after Filebeat stops; it never takes over an arbitrary tree.
    """
    data = BEAT / "data"
    meta = data / "meta.json"
    if not meta.exists():
        return
    entry = installation.journal["directories"].get(str(data))
    if not entry or not same_resource(data, entry):
        fail("NODE_FILEBEAT_DATA_NOT_OWNED")
    metadata = read_json(meta)
    if not installation.journal.get("filebeat_uuid") or metadata.get("uuid") != installation.journal["filebeat_uuid"]:
        fail("NODE_FILEBEAT_IDENTITY_UNCONFIRMED")
    for directory in (data / "registry", data / "registry/filebeat"):
        if directory.exists():
            info = safe_path(directory).lstat()
            if not stat.S_ISDIR(info.st_mode):
                fail("NODE_FILEBEAT_REGISTRY_INVALID")
            installation.journal["directories"][str(directory)] = {"device": info.st_dev, "inode": info.st_ino, "retain": True}
    allowed = [meta, data / "filebeat.lock"]
    directory = data / "registry/filebeat"
    if directory.exists():
        for path in directory.iterdir():
            if not (path.name in ("meta.json", "active.dat", "active.dat.new", "checkpoint.new", "log.json") or re.fullmatch(r"[0-9]+\.json", path.name)):
                continue
            raw = private_read(path, 64 << 20)
            if path.name.startswith("active.dat"):
                # Beats 9.5.4 stores a plain checkpoint path, not JSON.
                checkpoint = Path(raw.decode())
                if not checkpoint.is_absolute():
                    checkpoint = directory / checkpoint
                if checkpoint.parent != directory or not re.fullmatch(r"[0-9]+\.json", checkpoint.name) or not safe_path(checkpoint).is_file():
                    fail("NODE_FILEBEAT_REGISTRY_INVALID")
                allowed.append(path)
                continue
            rows = [json.loads(line) for line in raw.splitlines() if line.strip()]
            if not rows or not all(isinstance(row, dict) for row in rows):
                fail("NODE_FILEBEAT_REGISTRY_INVALID")
            if path.name == "meta.json":
                if len(rows) != 1 or str(rows[0].get("version")) != "1":
                    fail("NODE_FILEBEAT_REGISTRY_INVALID")
            else:
                for row in rows:
                    if not ((row.get("op") in ("set", "remove", "reset") and type(row.get("id")) is int) or
                            (isinstance(row.get("k"), str) and row["k"].startswith("filestream::")) or
                            (isinstance(row.get("_key"), str) and row["_key"].startswith("filestream::"))):
                        fail("NODE_FILEBEAT_REGISTRY_INVALID")
            allowed.append(path)
    if (data / "filebeat.lock").exists() and private_read(data / "filebeat.lock") != b"":
        fail("NODE_FILEBEAT_LOCK_FORMAT_INVALID")
    for path in allowed:
        if path.exists():
            installation.remember(path, True)


def clean_sockets(installation):
    directory = EDGE / "run"
    record = installation.journal["directories"].get(str(directory))
    if not record or not same_resource(directory, record):
        return
    for name in ("mh.sock", "ms.sock"):
        path = safe_path(directory / name)
        if not path.exists():
            continue
        info = path.lstat()
        if not stat.S_ISSOCK(info.st_mode) or info.st_uid != os.geteuid():
            fail("NODE_SOCKET_OWNERSHIP_INVALID")
        with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as probe:
            try:
                probe.connect(str(path))
            except ConnectionRefusedError:
                pass
            else:
                fail("NODE_RUNTIME_STILL_ACTIVE")
        if path.lstat().st_ino != info.st_ino:
            fail("NODE_SOCKET_CHANGED")
        path.unlink()


def command_status(args):
    return subprocess.run(args, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                          timeout=120, check=False).returncode


def remove_network(installation, errors):
    """Never flush tables or guess ownership from a generic cdn-* prefix."""
    network = installation.journal.setdefault("network", {"firewall": [], "ipsets": []})
    owner = installation.journal["owner"]
    prefix = "cdn_go_" + owner.replace("-", "")[:12] + "_"
    for record in list(network["firewall"]):
        try:
            args = record.get("delete", [])
            marker = "cdn-go:" + owner
            if (record.get("owner") != owner or record.get("tool") not in ("iptables", "ip6tables") or
                    len(args) < 9 or args[:3] != ["-t", "filter", "-D"] or
                    args[3] not in ("INPUT", "FORWARD", "OUTPUT") or
                    any(not isinstance(arg, str) or "\n" in arg for arg in args) or
                    "--comment" not in args or args[args.index("--comment") + 1] != marker or
                    any(arg in ("-F", "--flush", "-X", "--delete-chain", "-P", "--policy") for arg in args)):
                fail("NODE_FIREWALL_OWNERSHIP_UNPROVEN")
            probe = args.copy(); probe[2] = "-C"
            status = command_status([record["tool"], *probe])
            if status not in (0, 1):
                fail("NODE_FIREWALL_CHECK_FAILED")
            if status == 1:
                # A failed check is not enough to classify an absent rule: the
                # readable chain must also prove that this owner marker is gone.
                rules = run([record["tool"], "-t", "filter", "-S", args[3]]).decode()
                if marker in rules:
                    fail("NODE_FIREWALL_ABSENCE_UNCONFIRMED")
            if status == 0 and command_status([record["tool"], *args]) != 0:
                fail("NODE_FIREWALL_REMOVE_FAILED")
            network["firewall"].remove(record)
        except (Failure, OSError, ValueError, IndexError, subprocess.SubprocessError):
            errors.append("NODE_FIREWALL_RETAINED:" + str(record.get("tool", "unknown")))
    for record in list(network["ipsets"]):
        try:
            name = record.get("name", "")
            if record.get("owner") != owner or not re.fullmatch(re.escape(prefix) + r"[a-z0-9_]{1,10}", name):
                fail("NODE_IPSET_OWNERSHIP_UNPROVEN")
            names = run(["ipset", "list", "-name"]).decode().splitlines()
            if name in names:
                run(["ipset", "destroy", name])
            network["ipsets"].remove(record)
        except (Failure, OSError, ValueError, subprocess.SubprocessError):
            errors.append("NODE_IPSET_RETAINED:" + str(record.get("name", "unknown")))


def cache_directories(installation):
    """The Agent creates a cache directory and its "-data" sibling, and records a directory only when it created
    it. --purge-data empties exactly those; a directory that existed before is never listed. A directory that
    holds the journal, units or rotation file is never a cache. / U-111"""
    directories = installation.journal["directories"]
    found = []
    for path in directories:
        twin = path[:-5] if path.endswith("-data") else None
        if (twin and (twin in directories or Path(twin).is_dir())) or path + "-data" in directories:
            if not any(Path(path) in protected.parents for protected in (MANIFEST, UNITS / "unit", ROTATION)):
                found.append(path)
    return sorted(found)


def empty_directory(path, entry):
    """Remove everything below an owned cache directory without following a link or crossing a mount."""
    flags = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW

    def walk(directory, device):
        for name in os.listdir(directory):
            if not stat.S_ISDIR(os.stat(name, dir_fd=directory, follow_symlinks=False).st_mode):
                os.unlink(name, dir_fd=directory)
                continue
            child = os.open(name, flags, dir_fd=directory)
            try:
                if os.fstat(child).st_dev != device:
                    fail("NODE_CACHE_MOUNT_RETAINED")
                walk(child, device)
            finally:
                os.close(child)
            os.rmdir(name, dir_fd=directory)

    root = os.open(safe_path(path), flags)
    try:
        info = os.fstat(root)
        if (info.st_dev, info.st_ino) != (entry["device"], entry["inode"]):
            fail("NODE_DIRECTORY_OWNERSHIP_CHANGED")
        walk(root, info.st_dev)
    finally:
        os.close(root)


def uninstall(purge=False):
    master_guard()
    if not MANIFEST.exists():
        fail("NODE_INSTALL_JOURNAL_REQUIRED")
    installation = Installation()
    active = AGENT / "upgrades/active.json"
    if active.exists() and read_json(active).get("phase") != "DONE":
        fail("NODE_UPGRADE_RECOVERY_REQUIRED")
    if purge:
        purge_guard()
    say("[1/3] 停止节点服务")
    errors = []
    running = False
    for unit in ("cdn-agent.service", "cdn-filebeat.service", "cdn-edge.service"):
        path = UNITS / unit
        record = installation.journal["files"].get(str(path))
        if not record:
            continue
        try:
            if path.exists() and (not same_resource(path, record) or record.get("sha256") != checksum(path)):
                fail("NODE_SERVICE_OWNERSHIP_CHANGED")
            if path.exists():
                run(["systemctl", "stop", unit])
                run(["systemctl", "disable", unit])
        except (Failure, OSError, subprocess.SubprocessError) as error:
            errors.append(str(error) + ":" + str(path))
            running = True
    writer_locks = []
    for path in (AGENT / "state/process.lock", AGENT / "upgrades/recovery.lock"):
        if not path.exists():
            continue
        private_read(path)
        file = path.open("r+b")
        try:
            fcntl.flock(file, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except OSError:
            file.close()
            fail("NODE_WRITER_STILL_RUNNING")
        writer_locks.append(file)
    installation.journal = read_json(MANIFEST)
    if not running:
        try:
            clean_sockets(installation)
            if purge:
                adopt_filebeat_registry(installation)
        except (Failure, OSError, ValueError) as error:
            errors.append(str(error) if isinstance(error, Failure) else "NODE_RUNTIME_OWNERSHIP_UNPROVEN")
            running = True  # preserve identity/state when a writer or owner is uncertain
    if purge and not running:
        purge_guard(verified=True)  # after the writer has stopped; do not race a new batch
    if purge:
        for record in installation.journal.get("network", {}).get("ipsets", []):
            print("NETWORK_IPSET " + str(record.get("name", "unknown")))
        for record in installation.journal.get("network", {}).get("firewall", []):
            print("NETWORK_FIREWALL " + str(record.get("tool", "unknown")))
        for path, record in sorted(installation.journal["files"].items()):
            print(("DATA " if record["retain"] else "DEPLOYMENT ") + path)
        for path in sorted(installation.journal["directories"]):
            print("DIRECTORY " + path)
        for path in cache_directories(installation):
            print("CACHE_CONTENTS " + path)
    say("[2/3] 清理防火墙规则" + ("和缓存" if purge else ""))
    remove_network(installation, errors)
    if purge and not running:
        for path in cache_directories(installation):
            try:
                if os.path.lexists(path):
                    empty_directory(path, installation.journal["directories"][path])
            except (Failure, OSError) as error:
                errors.append(str(error) + ":" + path)
    say("[3/3] 删除" + ("全部程序和数据" if purge else "程序文件（保留数据）"))
    # No recursive delete: foreign files and symlink targets are never adopted.
    for path, record in list(installation.journal["files"].items()):
        if Path(path) in (Path(str(MANIFEST) + ".lock"), MANIFEST.parent / "installer.lock"):
            continue
        if (record["retain"] and not purge) or running:
            continue
        try:
            target = Path(path)
            safe_path(target.parent)
            if target.exists() or target.is_symlink():
                if not same_resource(target, record):
                    fail("NODE_RESOURCE_OWNERSHIP_CHANGED")
                if not target.is_file() and not (target.is_symlink() and record.get("target")):
                    fail("NODE_RESOURCE_NOT_FILE")
                target.unlink()
            installation.journal["files"].pop(path)
        except (Failure, OSError) as error:
            errors.append(str(error) + ":" + path)
    try:
        run(["systemctl", "daemon-reload"])
    except Failure as error:
        errors.append(str(error))
    if purge and not running:
        for path, record in sorted(installation.journal["directories"].items(), key=lambda row: len(Path(row[0]).parts), reverse=True):
            if Path(path) in (MANIFEST.parent, AGENT, BASE):
                continue  # journal and retry locks must remain until all work succeeds
            try:
                target = safe_path(path)
                if target.exists():
                    if not same_resource(target, record):
                        fail("NODE_DIRECTORY_OWNERSHIP_CHANGED")
                    target.rmdir()
                installation.journal["directories"].pop(path)
            except (Failure, OSError):
                errors.append("NODE_DIRECTORY_RETAINED:" + path)
    installation.journal["phase"] = "UNINSTALL_PARTIAL" if errors else "UNINSTALLED"
    installation.save()
    if purge and not errors:
        # Unknown files in the journal directory also preserve the retry manifest.
        expected = {MANIFEST, Path(str(MANIFEST) + ".lock"), MANIFEST.parent / "installer.lock"}
        unknown = set(MANIFEST.parent.iterdir()) - expected
        if unknown:
            errors.extend("NODE_UNOWNED_RETAINED:" + str(path) for path in sorted(unknown))
        else:
            for path in expected - {MANIFEST}:
                if path.exists():
                    record = installation.journal["files"].get(str(path))
                    if not record or not same_resource(path, record) or path.stat().st_size != 0:
                        errors.append("NODE_LOCK_RETAINED:" + str(path))
            if not errors:
                for path in expected:
                    path.unlink(missing_ok=True)
            for directory in (MANIFEST.parent, AGENT, BASE):
                record = installation.journal["directories"].get(str(directory))
                if record and directory.exists() and same_resource(directory, record):
                    try:
                        directory.rmdir()
                    except OSError:
                        pass  # parents may contain other products; never recurse
    else:
        for path, record in sorted(installation.journal["files"].items()):
            if record["retain"]:
                print("RETAINED " + path)
    for file in writer_locks:
        file.close()
    if errors:
        installation.journal["phase"] = "UNINSTALL_PARTIAL"
        installation.save()
        for error in errors:
            print(error, file=sys.stderr)
        fail("NODE_UNINSTALL_PARTIAL; failures=" + str(len(errors)))
    say("节点已彻底清除。" if purge else "节点已卸载，数据保留在 /opt/cdn-go。")
    print("NODE_PURGED" if purge else "NODE_UNINSTALLED_DATA_RETAINED")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--master")
    parser.add_argument("--ca-file")
    parser.add_argument("--ca-sha256")
    parser.add_argument("--release-public-key")
    parser.add_argument("--main-ip")
    parser.add_argument("--repair", action="store_true")
    parser.add_argument("--rotate-release-key", action="store_true")
    parser.add_argument("--uninstall", action="store_true")
    parser.add_argument("--purge-data", action="store_true")
    args = parser.parse_args()
    args._token = os.environ.pop("CDN_AGENT_INSTALL_TOKEN", "")
    if args.uninstall:
        if os.geteuid() != 0:
            fail("NODE_ROOT_REQUIRED")
        if any((args.repair, args.master, args.ca_file, args.ca_sha256, args.release_public_key, args.main_ip, args._token)):
            fail("NODE_UNINSTALL_PARAMETERS_INVALID")
        lock = safe_path(MANIFEST.parent / "installer.lock")
        if not MANIFEST.exists():
            fail("NODE_INSTALL_JOURNAL_REQUIRED")
        with lock.open("a+b") as file:
            os.fchmod(file.fileno(), 0o600)
            fcntl.flock(file, fcntl.LOCK_EX | fcntl.LOCK_NB)
            installation = Installation()
            previous = installation.journal["files"].get(str(lock))
            if previous and not same_resource(lock, previous):
                fail("NODE_INSTALL_LOCK_CHANGED")
            if os.fstat(file.fileno()).st_size != 0:
                fail("NODE_INSTALL_LOCK_UNSAFE")
            installation.remember(lock, True)
            uninstall(args.purge_data)
        return
    if args.purge_data:
        fail("NODE_PURGE_REQUIRES_UNINSTALL")
    if args.rotate_release_key:
        if os.geteuid() != 0:
            fail("NODE_ROOT_REQUIRED")
        if not args.release_public_key or any((args.repair, args.master, args.ca_file, args.ca_sha256, args.main_ip, args._token)):
            fail("NODE_ROTATE_PARAMETERS_INVALID")
        lock = safe_path(MANIFEST.parent / "installer.lock")
        if not MANIFEST.exists():
            fail("NODE_ROTATE_IDENTITY_REQUIRED")
        with lock.open("a+b") as file:
            os.fchmod(file.fileno(), 0o600)
            fcntl.flock(file, fcntl.LOCK_EX | fcntl.LOCK_NB)
            installation = Installation()
            previous = installation.journal["files"].get(str(lock))
            if previous and not same_resource(lock, previous):
                fail("NODE_INSTALL_LOCK_CHANGED")
            installation.rotate_release_key(args.release_public_key)
        return
    say("[1/6] 检查系统环境（系统版本、内存、端口、依赖命令）")
    admission = preflight(args.repair)
    missing = []
    current = safe_path(AGENT / "install")
    while not current.exists():
        missing.append(current)
        current = current.parent
    safe_path(AGENT / "install").mkdir(parents=True, mode=0o700, exist_ok=True)
    filesystem_capabilities(AGENT / "install")
    lock = AGENT / "install/installer.lock"
    with lock.open("a+b") as file:
        os.fchmod(file.fileno(), 0o600)
        fcntl.flock(file, fcntl.LOCK_EX | fcntl.LOCK_NB)
        installation = Installation()
        for directory in missing:
            info = directory.lstat()
            installation.journal["directories"][str(directory)] = {"device": info.st_dev, "inode": info.st_ino, "retain": True}
        installation.journal["admission"] = admission
        installation.save()
        installation.remember(lock, True)
        installation.install(args)


if __name__ == "__main__":
    try:
        main()
    except (Failure, OSError, ValueError, KeyError, subprocess.SubprocessError) as error:
        code = str(error) if isinstance(error, Failure) else "NODE_INSTALL_FAILED"
        print(code, file=sys.stderr)
        print(explain(code, "--uninstall" in sys.argv), file=sys.stderr, flush=True)
        sys.exit(1)
