#!/bin/sh
set -eu
# Messages are Chinese: keep UTF-8 whatever the shell locale is.
export PYTHONUTF8=1
command -v python3 >/dev/null 2>&1 || { echo MONITOR_PYTHON_3_9_REQUIRED >&2; exit 1; }
python3 -c 'import sys; sys.exit(0 if sys.version_info >= (3,9) else 1)' || { echo MONITOR_PYTHON_3_9_REQUIRED >&2; exit 1; }
exec python3 - --uninstall "$@" <<'CDN_MONITOR_PYTHON'
#!/usr/bin/env python3
"""M4-05/U-064 standalone monitor installer; Python >=3.9, stdlib only.

Only imported tests may inject roots/runners. The CLI has no filesystem-root,
TLS bypass, purge, force, or dependency-install switch.
"""
import argparse
import base64
import datetime
import fcntl
import hashlib
import hmac
import json
import os
from pathlib import Path
import platform
import re
import shutil
import ssl
import stat
import struct
import subprocess
import sys
import tempfile
import urllib.error
import urllib.parse
import urllib.request
import uuid
from contextlib import contextmanager

ASSETS = {'unit': '[Unit]\nDescription=CDN-Go independent monitor point\nAfter=network-online.target\nWants=network-online.target\n\n[Service]\nType=simple\nUser=root\nUMask=0077\nExecStart=/opt/cdn-go/monitor/bin/cdn-monitor run --config /opt/cdn-go/monitor/conf/monitor.yaml\nRestart=on-failure\nRestartSec=10\nNoNewPrivileges=true\nCapabilityBoundingSet=CAP_NET_RAW\nAmbientCapabilities=CAP_NET_RAW\nProtectSystem=strict\nReadWritePaths=/opt/cdn-go/monitor/state\nProtectHome=true\nPrivateTmp=true\nRestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX\n\n[Install]\nWantedBy=multi-user.target\n'}
BASE = Path("/opt/cdn-go")
ROOT = BASE / "monitor"
UNITS = Path("/etc/systemd/system")
UNIT = "cdn-monitor.service"
NAME = re.compile(r"[a-zA-Z0-9][a-zA-Z0-9._+-]{0,127}\Z")
HEX = re.compile(r"[0-9a-f]{64}\Z")
MINIMUMS = {"ubuntu": (22, 4), "debian": (12,), "rhel": (8,), "rocky": (8,),
            "almalinux": (8,), "ol": (8,), "centos": (9,), "fedora": (43,),
            "opensuse-leap": (16,)}


class Failure(Exception):
    pass


def fail(code):
    raise Failure(code)


def run(args, env=None):
    # Remote/child error output may contain secrets; never print it.
    try:
        result = subprocess.run(args, env=env, stdout=subprocess.PIPE,
                                stderr=subprocess.PIPE, timeout=120, check=False)
    except (OSError, subprocess.TimeoutExpired):
        fail("MONITOR_COMMAND_UNAVAILABLE:" + Path(args[0]).name)
    if result.returncode:
        fail("MONITOR_COMMAND_FAILED:" + Path(args[0]).name)
    return result.stdout


def safe(path):
    path = Path(path)
    if not path.is_absolute() or str(path) != os.path.normpath(str(path)):
        fail("MONITOR_PATH_INVALID")
    current = Path("/")
    for part in path.parts[1:]:
        current /= part
        try:
            info = current.lstat()
        except FileNotFoundError:
            continue
        if stat.S_ISLNK(info.st_mode):
            fail("MONITOR_SYMLINK_REJECTED")
    return path


def read(path, limit=1 << 20, private=True):
    path = safe(path)
    info = path.lstat()
    if (not stat.S_ISREG(info.st_mode) or info.st_size > limit or
            (private and stat.S_IMODE(info.st_mode) != 0o600) or
            (not private and info.st_mode & 0o022)):
        fail("MONITOR_FILE_UNSAFE")
    with path.open("rb") as file:
        actual = os.fstat(file.fileno())
        if (actual.st_dev, actual.st_ino) != (info.st_dev, info.st_ino):
            fail("MONITOR_FILE_CHANGED")
        raw = file.read(limit + 1)
    if len(raw) > limit:
        fail("MONITOR_FILE_TOO_LARGE")
    return raw


def atomic(path, content, mode=0o600):
    path = safe(path)
    path.parent.mkdir(parents=True, mode=0o700, exist_ok=True)
    safe(path.parent)
    if path.exists() and not stat.S_ISREG(path.lstat().st_mode):
        fail("MONITOR_FILE_UNSAFE")
    fd, name = tempfile.mkstemp(prefix=".monitor-", dir=path.parent)
    try:
        with os.fdopen(fd, "wb") as file:
            file.write(content)
            os.fchmod(file.fileno(), mode)
            os.fsync(file.fileno())
        os.replace(name, path)
        directory = os.open(path.parent, os.O_RDONLY | os.O_DIRECTORY)
        try:
            os.fsync(directory)
        finally:
            os.close(directory)
    finally:
        if os.path.exists(name):
            os.unlink(name)


def strict(raw):
    def pairs(items):
        result = {}
        for key, value in items:
            if key in result:
                fail("MONITOR_JSON_DUPLICATE")
            result[key] = value
        return result
    try:
        return json.loads(raw, object_pairs_hook=pairs)
    except (ValueError, UnicodeError):
        fail("MONITOR_JSON_INVALID")


def encode(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":"),
                      ensure_ascii=False).encode()


def digest(raw):
    return hashlib.sha256(raw).hexdigest()


def runtime_parameters(value):
    limits = {"heartbeat_interval_seconds": 60, "poll_interval_seconds": 3600,
              "request_timeout_ms": 300000, "concurrency": 128}
    if not isinstance(value, dict) or set(value) != set(limits):
        fail("MONITOR_RUNTIME_REQUIRED")
    for key, maximum in limits.items():
        if type(value[key]) is not int or not 1 <= value[key] <= maximum:
            fail("MONITOR_RUNTIME_INVALID")
    return value


def supported(raw, architecture):
    fields = {}
    for line in raw.splitlines():
        if "=" in line:
            key, value = line.split("=", 1)
            fields[key] = value.strip().strip('"').strip("'")
    distro, version = fields.get("ID"), fields.get("VERSION_ID", "")
    if architecture != "x86_64" or distro not in MINIMUMS or not re.fullmatch(r"[0-9]+(?:\.[0-9]+)*", version):
        fail("MONITOR_UNSUPPORTED_SYSTEM")
    parts, minimum = tuple(map(int, version.split("."))), MINIMUMS[distro]
    if parts + (0,) * max(0, len(minimum) - len(parts)) < minimum:
        fail("MONITOR_SYSTEM_VERSION_TOO_OLD")
    text = fields.get("VERSION", "") + " " + fields.get("PRETTY_NAME", "")
    if re.search(r"beta|alpha|preview|prerelease|rawhide|testing|unstable|development|sid", text, re.I):
        fail("MONITOR_PRERELEASE_SYSTEM")
    if distro == "centos" and "stream" not in (fields.get("NAME", "") + text).lower():
        fail("MONITOR_CENTOS_STREAM_REQUIRED")


def preflight():
    if os.geteuid() != 0 or platform.system() != "Linux":
        fail("MONITOR_LINUX_ROOT_REQUIRED")
    if sys.version_info < (3, 9):
        fail("MONITOR_PYTHON_3_9_REQUIRED")
    supported(Path("/etc/os-release").read_text(), os.uname().machine)
    if not Path("/run/systemd/system").is_dir():
        fail("MONITOR_SYSTEMD_REQUIRED")
    for command in ("openssl", "systemctl"):
        if not shutil.which(command):
            fail("MONITOR_PREREQUISITE_MISSING:" + command)
    # The binary proves CAP_NET_RAW before any registration request.


def say(text):
    """Progress for the person running the command; machine codes stay in English."""
    print(text, flush=True)


# 失败代码保持不变，便于排查；下面是给操作人看的说明。按前缀匹配。
HINTS = (
    ("MONITOR_LINUX_ROOT_REQUIRED", "请在 Linux 上用 root 账号执行。"),
    ("MONITOR_UNSUPPORTED_SYSTEM", "不支持这个操作系统或处理器架构。"),
    ("MONITOR_SYSTEM_VERSION_TOO_OLD", "操作系统版本太旧。"),
    ("MONITOR_PYTHON_3_9_REQUIRED", "Python 版本太旧（至少 3.9）。"),
    ("MONITOR_SYSTEMD_REQUIRED", "需要使用 systemd 的系统。"),
    ("MONITOR_PREREQUISITE_MISSING", "缺少上面列出的命令，请先用系统包管理器安装。"),
    ("MONITOR_EXISTING_INSTALLATION_REQUIRES_REPAIR", "这台机器已经装过监控点；修复安装请使用 --repair。"),
    ("MONITOR_MASTER_INSTALLED", "这台机器装有主控，请换一台机器安装监控点。"),
    ("MONITOR_EXPLICIT_INSTALL_PARAMETERS_REQUIRED", "参数不全，请完整复制主控页面给出的安装命令。"),
    ("MONITOR_INSTALL_TOKEN_INVALID", "安装令牌不对，请从主控页面重新复制安装命令。"),
    ("MONITOR_CA", "主控通信证书与指纹不一致，请重新复制证书和安装命令。"),
    ("MONITOR_DOWNLOAD", "连不上主控或主控拒绝下载，请检查网络和安装命令是否过期。"),
    ("MONITOR_RELEASE_KEY", "发布公钥不正确。"),
    ("MONITOR_SIGNATURE_INVALID", "安装包签名校验失败，请确认发布公钥是否正确。"),
    ("MONITOR_PARTIAL_UNINSTALL", "部分内容没能删除，详情见安装报告。"),
)


def explain(code, uninstalling=False):
    action = "卸载" if uninstalling else "安装"
    for prefix, hint in HINTS:
        if code.startswith(prefix):
            return action + "没有完成：" + hint
    return action + "没有完成，请把上面的错误代码发给管理员。"


@contextmanager
def installer_lock(path=Path("/run/lock/cdn-monitor-installer.lock")):
    path = safe(path)
    fd = os.open(path, os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600)
    try:
        info = os.fstat(fd)
        if not stat.S_ISREG(info.st_mode) or stat.S_IMODE(info.st_mode) != 0o600 or info.st_uid != os.geteuid():
            fail("MONITOR_INSTALL_LOCK_UNSAFE")
        try:
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            fail("MONITOR_INSTALLER_ALREADY_RUNNING")
        yield
    finally:
        os.close(fd)


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        fail("MONITOR_REDIRECT_REJECTED")


class Channel:
    def __init__(self, master, ca, ca_sha256, token):
        value = urllib.parse.urlsplit(master)
        if (value.scheme != "https" or not value.hostname or value.username or value.password or
                value.query or value.fragment or value.path not in ("", "/") or
                "\r" in master or "\n" in master or not HEX.fullmatch(ca_sha256)):
            fail("MONITOR_MASTER_URL_INVALID")
        try:
            der = ssl.PEM_cert_to_DER_cert(read(ca).decode())
        except (ValueError, UnicodeError):
            fail("MONITOR_CA_INVALID")
        if not hmac.compare_digest(digest(der), ca_sha256):
            fail("MONITOR_CA_FINGERPRINT_MISMATCH")
        context = ssl.create_default_context(cafile=str(ca))
        context.minimum_version = ssl.TLSVersion.TLSv1_2
        self.opener = urllib.request.build_opener(urllib.request.ProxyHandler({}),
                                                urllib.request.HTTPSHandler(context=context), NoRedirect())
        self.master, self.token = master.rstrip("/"), token

    def get(self, path, maximum):
        if not path.startswith("/monitor/v1/") or any(c in path for c in "?#\r\n"):
            fail("MONITOR_PATH_INVALID")
        request = urllib.request.Request(self.master + path,
                                         headers={"Authorization": "Bearer " + self.token})
        try:
            with self.opener.open(request, timeout=60) as response:
                if response.status != 200:
                    fail("MONITOR_DOWNLOAD_REJECTED")
                raw = response.read(maximum + 1)
        except (urllib.error.URLError, TimeoutError):
            fail("MONITOR_DOWNLOAD_FAILED")
        if len(raw) > maximum:
            fail("MONITOR_DOWNLOAD_TOO_LARGE")
        return raw


def verify_binding(metadata, key_file, key_sha256, expected_version, runner=run):
    fields = {"version", "manifest_sha256", "name", "sha256", "size", "manifest", "signature", "runtime"}
    if not isinstance(metadata, dict) or set(metadata) != fields or metadata["version"] != expected_version or not NAME.fullmatch(expected_version):
        fail("MONITOR_BINDING_INVALID")
    if not NAME.fullmatch(metadata["name"]) or not HEX.fullmatch(metadata["sha256"]) or not HEX.fullmatch(metadata["manifest_sha256"]):
        fail("MONITOR_BINDING_INVALID")
    size = str(metadata["size"])
    if not re.fullmatch(r"[1-9][0-9]*", size) or int(size) > 256 << 20:
        fail("MONITOR_ARTIFACT_SIZE_INVALID")
    runtime_parameters(metadata["runtime"])
    public = read(key_file, 16384)
    if not HEX.fullmatch(key_sha256):
        fail("MONITOR_RELEASE_KEY_REQUIRED")
    with tempfile.TemporaryDirectory(prefix="cdn-monitor-verify-") as work:
        work = Path(work).resolve()
        (work / "key").write_bytes(public)
        der = runner(["openssl", "pkey", "-pubin", "-in", str(work / "key"), "-outform", "DER"])
        if len(der) != 44 or der[:12] != bytes.fromhex("302a300506032b6570032100"):
            fail("MONITOR_ED25519_RELEASE_KEY_REQUIRED")
        if not hmac.compare_digest(digest(der), key_sha256):
            fail("MONITOR_RELEASE_KEY_FINGERPRINT_MISMATCH")
        try:
            manifest_raw = base64.b64decode(metadata["manifest"], validate=True)
            signature = base64.b64decode(metadata["signature"] + "=" * (-len(metadata["signature"]) % 4), altchars=b"-_", validate=True)
        except (ValueError, TypeError):
            fail("MONITOR_SIGNATURE_INVALID")
        if len(manifest_raw) > 65536 or len(signature) != 64:
            fail("MONITOR_SIGNATURE_INVALID")
        manifest = strict(manifest_raw)
        if (not isinstance(manifest, dict) or set(manifest) != {"schema", "version", "channel", "published_at", "minimum_upgrade_version", "files"} or
                manifest["schema"] != "v1" or manifest["version"] != expected_version or
                manifest["channel"] not in ("stable", "trial") or not isinstance(manifest["files"], list)):
            fail("MONITOR_MANIFEST_INVALID")
        if not NAME.fullmatch(manifest["minimum_upgrade_version"]) or not 1 <= len(manifest["files"]) <= 32:
            fail("MONITOR_MANIFEST_INVALID")
        try:
            parsed = datetime.datetime.strptime(manifest["published_at"], "%Y-%m-%dT%H:%M:%SZ")
            if parsed.strftime("%Y-%m-%dT%H:%M:%SZ") != manifest["published_at"]:
                fail("MONITOR_MANIFEST_INVALID")
        except (ValueError, TypeError):
            fail("MONITOR_MANIFEST_INVALID")
        names = set()
        for file in manifest["files"]:
            if (not isinstance(file, dict) or set(file) != {"name", "sha256", "size"} or
                    not NAME.fullmatch(file["name"]) or not HEX.fullmatch(file["sha256"]) or
                    type(file["size"]) is not int or file["size"] <= 0 or file["name"] in names):
                fail("MONITOR_MANIFEST_INVALID")
            names.add(file["name"])
        canonical = encode(manifest)
        if digest(canonical) != metadata["manifest_sha256"]:
            fail("MONITOR_MANIFEST_DIGEST_MISMATCH")
        (work / "data").write_bytes(b"cdn-go-release-manifest-v1\n" + canonical)
        (work / "sig").write_bytes(signature)
        runner(["openssl", "pkeyutl", "-verify", "-pubin", "-inkey", str(work / "key"),
                "-rawin", "-in", str(work / "data"), "-sigfile", str(work / "sig")])
        matches = [f for f in manifest["files"] if f == {"name": metadata["name"], "sha256": metadata["sha256"], "size": int(size)}]
        if len(matches) != 1:
            fail("MONITOR_ARTIFACT_NOT_SIGNED")
    return int(size)


def verify_artifact(raw, binding):
    if len(raw) != int(binding["size"]) or not hmac.compare_digest(digest(raw), binding["sha256"]):
        fail("MONITOR_ARTIFACT_DIGEST_MISMATCH")
    if len(raw) < 20 or raw[:6] != b"\x7fELF\x02\x01" or struct.unpack("<H", raw[18:20])[0] != 62:
        fail("MONITOR_LINUX_AMD64_ELF_REQUIRED")


class Installer:
    def __init__(self, root=ROOT, units=UNITS, runner=run):
        self.root, self.units, self.runner = safe(root), safe(units), runner
        self.manifest = self.root / "install/ownership.json"
        self.binding = self.root / "install/binding.json"
        self.config = self.root / "conf/monitor.yaml"
        self.binary = self.root / "bin/cdn-monitor"
        self.unit = self.units / UNIT

    def master_guard(self):
        for path in (self.root.parent / "bin/cdn-master", self.root.parent / "conf/server.yaml",
                     self.units / "cdn-master-api.service", self.units / "cdn-master-task.service"):
            if os.path.lexists(path):
                fail("MONITOR_MASTER_INSTALLED")
        for name in ("cdn-master-api.service", "cdn-master-task.service"):
            if self.runner(["systemctl", "show", name, "--property=LoadState", "--value"]).strip() != b"not-found":
                fail("MONITOR_MASTER_INSTALLED")

    def load(self):
        value = strict(read(self.manifest))
        if (not isinstance(value, dict) or value.get("schema") != 1 or value.get("root") != str(self.root) or
                value.get("unit") != str(self.unit) or not isinstance(value.get("files"), list) or
                not isinstance(value.get("retained"), list)):
            fail("MONITOR_OWNERSHIP_INVALID")
        try:
            if str(uuid.UUID(value["installation_id"])) != value["installation_id"]:
                fail("MONITOR_OWNERSHIP_INVALID")
        except (ValueError, KeyError):
            fail("MONITOR_OWNERSHIP_INVALID")
        expected = {str(self.binary), str(self.unit)}
        if {f.get("path") for f in value["files"]} != expected or len(value["files"]) != 2:
            fail("MONITOR_OWNERSHIP_INVALID")
        for entry in value["files"]:
            if not HEX.fullmatch(entry.get("sha256", "")):
                fail("MONITOR_OWNERSHIP_INVALID")
        return value

    def unit_bytes(self):
        value = ASSETS.get("unit")
        if value is None:
            value = Path(__file__).with_name(UNIT).read_text()
        return value.replace(str(ROOT), str(self.root)).encode()

    def _deploy(self, raw, owner):
        atomic(self.binary, raw, 0o700)
        atomic(self.unit, self.unit_bytes(), 0o644)
        atomic(self.manifest, encode(owner))
        self.runner(["systemctl", "daemon-reload"])

    def install(self, args, channel=None):
        token = getattr(args, "_token", "")
        if args.repair:
            if token or any((args.master_url, args.ca_file, args.ca_sha256, args.release_public_key_file,
                             args.release_public_key_sha256, args.version)):
                fail("MONITOR_REPAIR_REJECTS_NEW_IDENTITY_OR_TRUST")
            owner = self.load()
            for path in owner["retained"]:
                safe(path)
            for name in ("identity.json", "local-key.json"):
                read(self.root / "state" / name, 16 << 20)
            cfg = strict(read(self.config))
            binding = strict(read(self.binding))
            for item in owner["static"]:
                if digest(read(item["path"])) != item["sha256"]:
                    fail("MONITOR_REPAIR_MATERIAL_CHANGED")
            verify_binding(binding, self.root / "conf/release-key.pem", owner["release_key_sha256"], binding["version"], self.runner)
            if not args.artifact_file:
                fail("MONITOR_REPAIR_ORIGINAL_ARTIFACT_REQUIRED")
            raw = read(args.artifact_file, 256 << 20, private=False)
            verify_artifact(raw, binding)
            for item in owner["files"]:
                if os.path.lexists(item["path"]) and digest(read(item["path"], 256 << 20, private=False)) != item["sha256"]:
                    fail("MONITOR_REPAIR_OWNERSHIP_CHANGED")
            if os.path.lexists(self.unit):
                self.runner(["systemctl", "stop", UNIT])
            self._deploy(raw, owner)
            self.runner([str(self.binary), "register", "--config", str(self.config), "--repair"])
        else:
            if os.path.lexists(self.root) or os.path.lexists(self.unit):
                fail("MONITOR_EXISTING_INSTALLATION_REQUIRES_REPAIR")
            if not all((args.master_url, args.ca_file, args.ca_sha256, args.release_public_key_file,
                        args.release_public_key_sha256, args.version, token)):
                fail("MONITOR_EXPLICIT_INSTALL_PARAMETERS_REQUIRED")
            try:
                decoded = base64.b64decode(token + "=" * (-len(token) % 4), altchars=b"-_", validate=True)
            except ValueError:
                fail("MONITOR_INSTALL_TOKEN_INVALID")
            if len(decoded) != 32 or base64.urlsafe_b64encode(decoded).decode().rstrip("=") != token:
                fail("MONITOR_INSTALL_TOKEN_INVALID")
            say("[2/5] 连接主控并核对安装信息")
            channel = channel or Channel(args.master_url, args.ca_file, args.ca_sha256, token)
            binding = strict(channel.get("/monitor/v1/installation", 1 << 20))
            size = verify_binding(binding, args.release_public_key_file, args.release_public_key_sha256, args.version, self.runner)
            say("[3/5] 下载并校验监控程序（%.1f MB）" % (size / 1048576))
            raw = read(args.artifact_file, size, private=False) if args.artifact_file else channel.get("/monitor/v1/artifacts/" + binding["name"], size)
            verify_artifact(raw, binding)
            # Trust, manifest and bytes are verified before the first execution.
            with tempfile.TemporaryDirectory(prefix="cdn-monitor-version-") as work:
                candidate = Path(work).resolve() / "cdn-monitor"
                atomic(candidate, raw, 0o700)
                if self.runner([str(candidate), "version"]).decode().strip() != binding["version"]:
                    fail("MONITOR_ARTIFACT_VERSION_MISMATCH")
                self.runner([str(candidate), "check-capability"])
            say("[4/5] 写入配置并向主控登记")
            ca, key = read(args.ca_file), read(args.release_public_key_file)
            self.root.mkdir(parents=True, mode=0o700)
            cfg = dict(binding["runtime"], master_url=args.master_url.rstrip("/"), root=str(self.root),
                       ca_file=str(self.root / "conf/master-ca.pem"), ca_sha256=args.ca_sha256)
            retained = [self.config, self.root / "conf/master-ca.pem", self.root / "conf/release-key.pem",
                        self.binding, self.root / "state", self.manifest, self.root / "install/report.json"]
            contents = [(self.config, encode(cfg)), (self.root / "conf/master-ca.pem", ca),
                        (self.root / "conf/release-key.pem", key), (self.binding, encode(binding))]
            owner = {"schema": 1, "installation_id": str(uuid.uuid4()), "root": str(self.root), "unit": str(self.unit),
                     "release_key_sha256": args.release_public_key_sha256,
                     "files": [{"path": str(self.binary), "sha256": digest(raw)}, {"path": str(self.unit), "sha256": digest(self.unit_bytes())}],
                     "retained": list(map(str, retained)), "static": [{"path": str(p), "sha256": digest(b)} for p, b in contents]}
            atomic(self.manifest, encode(owner))
            for path, content in contents:
                atomic(path, content)
            self._deploy(raw, owner)
            environment = dict(os.environ, CDN_MONITOR_INSTALL_TOKEN=token)
            self.runner([str(self.binary), "prepare", "--config", str(self.config)], env=environment)
            # The original token is now encrypted in the original registration intent.
            self.runner([str(self.binary), "register", "--config", str(self.config), "--repair"])
        say("[5/5] 启动监控服务")
        self.runner(["systemctl", "enable", "--now", UNIT])
        atomic(self.root / "install/report.json", encode({"status": "INSTALLED", "retained": owner["retained"]}))
        return owner

    def uninstall(self):
        self.master_guard()
        owner = self.load()
        errors, removed = [], []
        service_safe = False
        for entry in sorted(owner["files"], key=lambda f: f["path"] != str(self.unit)):
            path = Path(entry["path"])
            try:
                if not os.path.lexists(path):
                    if path == self.unit:
                        loaded = self.runner(["systemctl", "show", UNIT, "--property=LoadState", "--value"]).strip()
                        active = self.runner(["systemctl", "show", UNIT, "--property=ActiveState", "--value"]).strip()
                        if loaded != b"not-found" or active not in (b"inactive", b"dead", b""):
                            fail("MONITOR_SERVICE_OWNERSHIP_UNKNOWN")
                        service_safe = True
                    removed.append(str(path))
                    continue
                raw = read(path, 256 << 20, private=False)
                if digest(raw) != entry["sha256"]:
                    fail("MONITOR_OWNERSHIP_CHANGED")
                if path == self.unit:
                    self.runner(["systemctl", "stop", UNIT])
                    self.runner(["systemctl", "disable", UNIT])
                    service_safe = True
                elif not service_safe:
                    fail("MONITOR_SERVICE_NOT_STOPPED")
                path.unlink()
                removed.append(str(path))
            except (Failure, OSError):
                errors.append(str(path))
        try:
            self.runner(["systemctl", "daemon-reload"])
        except Failure:
            errors.append(str(self.unit) + ":daemon-reload")
        report = {"status": "PARTIAL" if errors else "UNINSTALLED", "removed": removed,
                  "retained": owner["retained"], "failures": errors}
        atomic(self.root / "install/report.json", encode(report))
        if errors:
            fail("MONITOR_PARTIAL_UNINSTALL:" + str(len(errors)))
        return report


def main():
    parser = argparse.ArgumentParser(description="Independent CDN-Go monitor installation; no purge/force option")
    parser.add_argument("--repair", action="store_true")
    parser.add_argument("--uninstall", action="store_true")
    parser.add_argument("--master-url")
    parser.add_argument("--ca-file", type=Path)
    parser.add_argument("--ca-sha256")
    parser.add_argument("--release-public-key-file", type=Path)
    parser.add_argument("--release-public-key-sha256")
    parser.add_argument("--version")
    parser.add_argument("--artifact-file", type=Path)
    args = parser.parse_args()
    args._token = os.environ.pop("CDN_MONITOR_INSTALL_TOKEN", "")
    if not args.uninstall:
        say("[1/5] 检查系统环境")
    preflight()
    with installer_lock():
        installer = Installer()
        if args.uninstall:
            if args.repair or args._token or any((args.master_url, args.ca_file, args.ca_sha256, args.release_public_key_file,
                                                args.release_public_key_sha256, args.version, args.artifact_file)):
                fail("MONITOR_UNINSTALL_ARGUMENT_INVALID")
            say("停止并删除监控服务（保留配置和数据）")
            report = installer.uninstall()
            say("卸载完成。")
        else:
            report = installer.install(args)
            say("安装完成。请到主控“监控点”页面确认它已在线。")
    print(json.dumps({"status": report.get("status", "INSTALLED"), "retained": report.get("retained", [])}))


if __name__ == "__main__":
    try:
        main()
    except Failure as error:
        print(str(error) + "; preserved installation data/report", file=sys.stderr)
        print(explain(str(error), "--uninstall" in sys.argv), file=sys.stderr, flush=True)
        sys.exit(1)
    except (OSError, ValueError, TypeError, KeyError):
        print("MONITOR_INSTALLATION_FAILED; preserved installation data/report", file=sys.stderr)
        print(explain("MONITOR_INSTALLATION_FAILED", "--uninstall" in sys.argv), file=sys.stderr, flush=True)
        sys.exit(1)

CDN_MONITOR_PYTHON
