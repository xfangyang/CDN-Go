#!/usr/bin/env python3
"""Owned M4-05 Linux daemon fixture. Secrets come only from a private material file.

This runner never creates server points/policies, signs releases, migrates data,
changes host DNS/firewalls, or touches another task's containers/state.
"""
import argparse
import base64
import fcntl
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import re
import ssl
import stat
import subprocess
import sys
import tempfile
import time
from contextlib import contextmanager

IMAGE = "alpine@sha256:1882fa4569e0c591ea092d3766c4893e19b8901a8e649de7067188aba3cc0679"
MASTER = "https://m405-master.test:7834"
HEX = re.compile(r"[0-9a-f]{64}\Z")
RUN = re.compile(r"[A-Za-z0-9][A-Za-z0-9_-]{0,63}\Z")
INSPECT = ('{"id":{{json .Id}},"labels":{{json .Config.Labels}},'
           '"image":{{json .Config.Image}},"imageId":{{json .Image}},'
           '"status":{{json .State.Status}},"user":{{json .Config.User}},'
           '"readOnly":{{json .HostConfig.ReadonlyRootfs}},'
           '"capAdd":{{json .HostConfig.CapAdd}},"capDrop":{{json .HostConfig.CapDrop}},'
           '"mounts":{{json .Mounts}}}')


class Failure(Exception):
    pass


def fail(code):
    raise Failure(code)


def run(args, env=None):
    try:
        result = subprocess.run(args, env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                timeout=180, check=False)
    except (OSError, subprocess.TimeoutExpired):
        fail("M405_PROCESS_COMMAND_UNAVAILABLE")
    if result.returncode:
        fail("M405_PROCESS_COMMAND_FAILED:" + (args[1] if args[0] == "docker" else "local"))
    return result.stdout


def safe(path):
    path = Path(path)
    if not path.is_absolute() or str(path) != os.path.normpath(str(path)) or any(c in str(path) for c in ",\r\n"):
        fail("M405_PROCESS_PATH_INVALID")
    for part in [path] + list(path.parents):
        if os.path.lexists(part) and part.is_symlink():
            fail("M405_PROCESS_SYMLINK_REJECTED")
    return path


def private_read(path, maximum=1 << 20):
    path = safe(path)
    before = path.lstat()
    if not stat.S_ISREG(before.st_mode) or stat.S_IMODE(before.st_mode) != 0o600 or before.st_size > maximum:
        fail("M405_PROCESS_PRIVATE_MATERIAL_REQUIRED")
    with path.open("rb") as stream:
        opened = os.fstat(stream.fileno())
        if (opened.st_dev, opened.st_ino) != (before.st_dev, before.st_ino):
            fail("M405_PROCESS_MATERIAL_CHANGED")
        raw = stream.read(maximum + 1)
    if len(raw) > maximum:
        fail("M405_PROCESS_MATERIAL_TOO_LARGE")
    return raw


def private_dir(path):
    path = safe(path)
    path.mkdir(parents=True, mode=0o700, exist_ok=True)
    if stat.S_IMODE(path.stat().st_mode) != 0o700:
        fail("M405_PROCESS_PRIVATE_DIRECTORY_REQUIRED")
    return path


def atomic(path, value):
    path = safe(path)
    raw = json.dumps(value, sort_keys=True, separators=(",", ":")).encode()
    if os.path.lexists(path):
        private_read(path, 16 << 20)
    fd, name = tempfile.mkstemp(prefix=".m405-", dir=path.parent)
    try:
        with os.fdopen(fd, "wb") as stream:
            os.fchmod(stream.fileno(), 0o600)
            stream.write(raw)
            os.fsync(stream.fileno())
        os.replace(name, path)
        directory = os.open(path.parent, os.O_RDONLY | os.O_DIRECTORY)
        try:
            os.fsync(directory)
        finally:
            os.close(directory)
    finally:
        if os.path.exists(name):
            os.unlink(name)


def digest(path):
    path = safe(path)
    h = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def object_pairs(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            fail("M405_PROCESS_DUPLICATE_JSON")
        result[key] = value
    return result


def decode(raw):
    return json.loads(raw, object_pairs_hook=object_pairs)


def point_id(raw):
    if not isinstance(raw, str) or not re.fullmatch(r"[1-9][0-9]*", raw) or int(raw) > (1 << 63) - 1:
        fail("M405_PROCESS_POINT_ID_INVALID")
    return raw


def runtime_parameters(value):
    limits = {"heartbeat_interval_seconds": 60, "poll_interval_seconds": 3600,
              "request_timeout_ms": 300000, "concurrency": 128}
    if not isinstance(value, dict) or set(value) != set(limits):
        fail("M405_PROCESS_RUNTIME_REQUIRED")
    if any(type(value[k]) is not int or not 1 <= value[k] <= limit for k, limit in limits.items()):
        fail("M405_PROCESS_RUNTIME_INVALID")


def material(path):
    value = decode(private_read(path))
    fields = {"schema", "runId", "probeAddress", "masterUrl", "masterCaFile", "masterCaSha256",
              "probeCaFile", "artifactFile", "artifactSha256", "artifactVersion", "points"}
    if not isinstance(value, dict) or set(value) != fields or value["schema"] != 1 or not RUN.fullmatch(value["runId"]):
        fail("M405_PROCESS_MATERIAL_INVALID")
    if value["masterUrl"] != MASTER:
        fail("M405_PROCESS_MASTER_TARGET_CHANGED")
    ip = ipaddress.IPv4Address(value["probeAddress"])
    if str(ip) != value["probeAddress"] or not any(ip in ipaddress.ip_network(c) for c in ("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16")):
        fail("M405_PROCESS_EXPLICIT_LOCAL_PRIVATE_IP_REQUIRED")
    for field in ("masterCaFile", "probeCaFile"):
        private_read(value[field])
    try:
        der = ssl.PEM_cert_to_DER_cert(private_read(value["masterCaFile"]).decode())
    except (ValueError, UnicodeError):
        fail("M405_PROCESS_CA_INVALID")
    if hashlib.sha256(der).hexdigest() != value["masterCaSha256"]:
        fail("M405_PROCESS_CA_FINGERPRINT_CHANGED")
    artifact = safe(value["artifactFile"])
    info = artifact.lstat()
    if not stat.S_ISREG(info.st_mode) or stat.S_IMODE(info.st_mode) != 0o600 or info.st_size > 256 << 20 or not HEX.fullmatch(value["artifactSha256"]) or digest(artifact) != value["artifactSha256"]:
        fail("M405_PROCESS_SIGNED_ARTIFACT_CHANGED")
    if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._+-]{0,127}", value["artifactVersion"]):
        fail("M405_PROCESS_ARTIFACT_VERSION_INVALID")
    if not isinstance(value["points"], list) or not 2 <= len(value["points"]) <= 32:
        fail("M405_PROCESS_MULTIPLE_POINTS_REQUIRED")
    seen = set()
    for point in value["points"]:
        if set(point) != {"pointId", "installToken", "runtime"} or point_id(point["pointId"]) in seen:
            fail("M405_PROCESS_POINT_MATERIAL_INVALID")
        seen.add(point["pointId"])
        token = point["installToken"]
        decoded = base64.b64decode(token + "=" * (-len(token) % 4), altchars=b"-_", validate=True)
        if len(decoded) != 32 or base64.urlsafe_b64encode(decoded).decode().rstrip("=") != token:
            fail("M405_PROCESS_INSTALL_TOKEN_INVALID")
        runtime_parameters(point["runtime"])
    return value


class Runner:
    def __init__(self, path, command=run):
        self.path = safe(path)
        self.value = material(path)
        self.command = command
        self.root = safe(self.path.parent / "monitor-process" / self.value["runId"])
        self.receipt = self.root / "receipt.json"
        self.binary = self.root / "cdn-monitor-executable"
        self.prefix = "cdn-go-m405-" + hashlib.sha256(self.value["runId"].encode()).hexdigest()[:12]

    def labels(self, pid, phase):
        return {"cdn-go.e2e.task": "M4-05", "cdn-go.e2e.run": self.value["runId"],
                "cdn-go.e2e.point": pid, "cdn-go.e2e.fixture": "monitor-process", "cdn-go.e2e.phase": phase}

    def point_root(self, pid):
        return self.root / pid

    def config(self, pid):
        return self.point_root(pid) / "monitor.yaml"

    def state(self, pid):
        return self.point_root(pid) / "persist"

    def name(self, pid, phase):
        return self.prefix + "-p" + pid + "-" + phase

    def container_args(self, pid, phase, readonly_state=False):
        args = ["--pull", "never", "--platform", "linux/amd64", "--name", self.name(pid, phase),
                "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--user", "0"]
        if phase == "snapshot":
            args += ["--network", "none"]
        else:
            args += ["--cap-add", "NET_RAW", "--add-host", "m405-master.test:" + self.value["probeAddress"]]
        for key, value in self.labels(pid, phase).items():
            args += ["--label", key + "=" + value]
        for source, target, readonly in self.mounts(pid, readonly_state):
            args += ["--mount", "type=bind,source=" + str(source) + ",target=" + target + (",readonly" if readonly else "")]
        return args

    def mounts(self, pid, readonly_state=False):
        return [(self.binary, "/usr/local/bin/cdn-monitor", True), (self.config(pid), "/monitor/config.yaml", True),
                (safe(self.value["masterCaFile"]), "/trust/master-ca.pem", True),
                (safe(self.value["probeCaFile"]), "/trust/probe-ca.pem", True),
                (self.state(pid), "/monitor/state", readonly_state)]

    def load(self):
        for path in [self.root] + [p for point in self.value["points"]
                                   for p in (self.point_root(point["pointId"]), self.state(point["pointId"]))]:
            info = safe(path).lstat()
            if not stat.S_ISDIR(info.st_mode) or stat.S_IMODE(info.st_mode) != 0o700:
                fail("M405_PROCESS_PRIVATE_DIRECTORY_REQUIRED")
        value = decode(private_read(self.receipt, 16 << 20))
        if (value.get("schema") != 1 or value.get("runId") != self.value["runId"] or
                value.get("image") != IMAGE or value.get("artifactSha256") != self.value["artifactSha256"] or
                value.get("masterCaSha256") != self.value["masterCaSha256"] or
                value.get("masterCaFileSha256") != digest(self.value["masterCaFile"]) or
                value.get("probeCaFileSha256") != digest(self.value["probeCaFile"]) or
                value.get("probeAddress") != self.value["probeAddress"] or
                set(value.get("points", {})) != {p["pointId"] for p in self.value["points"]}):
            fail("M405_PROCESS_RECEIPT_TARGET_CHANGED")
        for pid, point in value["points"].items():
            if digest(self.config(pid)) != point["configSha256"]:
                fail("M405_PROCESS_RETAINED_CONFIG_CHANGED")
        if digest(self.binary) != self.value["artifactSha256"]:
            fail("M405_PROCESS_EXECUTABLE_CHANGED")
        return value

    def inspect(self, entry, pid):
        value = decode(self.command(["docker", "inspect", "--format", INSPECT, entry["containerId"]]))
        if (value["id"] != entry["containerId"] or value["image"] != IMAGE or value["imageId"] != entry["imageId"] or
                any(value["labels"].get(k) != v for k, v in self.labels(pid, "daemon").items()) or value["user"] != "0" or not value["readOnly"] or
                [c.removeprefix("CAP_") for c in (value["capAdd"] or [])] != ["NET_RAW"] or value["capDrop"] != ["ALL"]):
            fail("M405_PROCESS_CONTAINER_OWNERSHIP_CHANGED")
        got = {(m["Source"], m["Destination"], not m["RW"]) for m in value["mounts"]}
        expected = {(str(p), target, readonly) for p, target, readonly in self.mounts(pid)}
        if got != expected:
            fail("M405_PROCESS_CONTAINER_MOUNTS_CHANGED")
        return value

    def snapshot_point(self, pid):
        args = ["docker", "run", "--rm"] + self.container_args(pid, "snapshot", readonly_state=True)
        args += ["--entrypoint", "/usr/local/bin/cdn-monitor", IMAGE, "snapshot", "--config", "/monitor/config.yaml"]
        last = None
        for _ in range(3):
            try:
                result = decode(self.command(args))
                if (set(result) != {"pointId", "registered", "identitySha256", "pendingCount", "pendingSha256", "completedCount"} or
                        result["pointId"] != pid or result["registered"] is not True or
                        not HEX.fullmatch(result["identitySha256"]) or type(result["pendingCount"]) is not int or
                        not 0 <= result["pendingCount"] <= 1024 or type(result["completedCount"]) is not int or not 0 <= result["completedCount"] <= 65536 or
                        (result["pendingCount"] == 0 and result["pendingSha256"] != "") or
                        (result["pendingCount"] > 0 and not HEX.fullmatch(result["pendingSha256"]))):
                    fail("M405_PROCESS_SNAPSHOT_INVALID")
                return result
            except Failure as error:
                last = error
                time.sleep(0.05)
        raise last

    def state_hashes(self, pid):
        result = {}
        for path in sorted(self.state(pid).rglob("*")):
            safe(path)
            if path.is_dir() and stat.S_IMODE(path.stat().st_mode) != 0o700:
                fail("M405_PROCESS_PRIVATE_DIRECTORY_REQUIRED")
            if path.is_file():
                private_read(path, 16 << 20)
                result[str(path.relative_to(self.state(pid)))] = digest(path)
        if "state/identity.json" not in result or "state/local-key.json" not in result:
            fail("M405_PROCESS_ORIGINAL_IDENTITY_MISSING")
        return result

    def register(self):
        if os.path.lexists(self.root):
            fail("M405_PROCESS_EXISTING_RUN_REQUIRES_RESUME")
        private_dir(self.root)
        image_id = self.command(["docker", "image", "inspect", IMAGE, "--format", "{{.Id}}"]).decode().strip()
        if not image_id.startswith("sha256:") or not HEX.fullmatch(image_id.removeprefix("sha256:")):
            fail("M405_PROCESS_IMAGE_CHANGED")
        raw = private_read(self.value["artifactFile"], 256 << 20)
        fd = os.open(self.binary, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o700)
        with os.fdopen(fd, "wb") as stream:
            stream.write(raw)
            stream.flush()
            os.fsync(stream.fileno())
        if digest(self.binary) != self.value["artifactSha256"]:
            fail("M405_PROCESS_EXECUTABLE_CHANGED")
        owner = {"schema": 1, "runId": self.value["runId"], "image": IMAGE, "imageId": image_id,
                 "artifactSha256": self.value["artifactSha256"], "artifactVersion": self.value["artifactVersion"],
                 "masterCaSha256": self.value["masterCaSha256"], "probeAddress": self.value["probeAddress"],
                 "masterCaFileSha256": digest(self.value["masterCaFile"]), "probeCaFileSha256": digest(self.value["probeCaFile"]),
                 "status": "REGISTERING", "points": {}}
        try:
            for point in self.value["points"]:
                pid = point["pointId"]
                private_dir(self.point_root(pid))
                private_dir(self.state(pid))
                cfg = dict(point["runtime"], master_url=MASTER, root="/monitor/state", ca_file="/trust/master-ca.pem",
                           ca_sha256=self.value["masterCaSha256"], probe_ca_file="/trust/probe-ca.pem")
                atomic(self.config(pid), cfg)
                owner["points"][pid] = {"configSha256": digest(self.config(pid)), "registered": False}
                atomic(self.receipt, owner)
                # Actual root/0600 bind read+write and raw-socket capability check.
                preflight = ('test "$(stat -c %a /monitor/config.yaml)" = 600; '
                             'test -r /trust/master-ca.pem; test -r /trust/probe-ca.pem; '
                             'umask 077; test ! -e /monitor/state/.permission-probe; '
                             'printf FAKE_M405_PERMISSION > /monitor/state/.permission-probe; '
                             'test "$(stat -c %a /monitor/state/.permission-probe)" = 600; '
                             'rm /monitor/state/.permission-probe; '
                             'test "$(/usr/local/bin/cdn-monitor version)" = "$EXPECTED_MONITOR_VERSION"; '
                             'exec /usr/local/bin/cdn-monitor check-capability')
                env = dict(os.environ, EXPECTED_MONITOR_VERSION=self.value["artifactVersion"])
                self.command(["docker", "run", "--rm"] + self.container_args(pid, "preflight") +
                             ["-e", "EXPECTED_MONITOR_VERSION", "--entrypoint", "/bin/sh", IMAGE, "-ec", preflight], env=env)
                env = dict(os.environ, CDN_MONITOR_INSTALL_TOKEN=point["installToken"])
                self.command(["docker", "run", "--rm"] + self.container_args(pid, "register") +
                             ["-e", "CDN_MONITOR_INSTALL_TOKEN", "--entrypoint", "/usr/local/bin/cdn-monitor", IMAGE,
                              "register", "--config", "/monitor/config.yaml"], env=env)
                owner["points"][pid]["registered"] = True
                atomic(self.receipt, owner)
                cid = self.command(["docker", "create"] + self.container_args(pid, "daemon") +
                                   ["--entrypoint", "/usr/local/bin/cdn-monitor", IMAGE, "run", "--config", "/monitor/config.yaml"]).decode().strip()
                if not HEX.fullmatch(cid):
                    fail("M405_PROCESS_CONTAINER_ID_INVALID")
                owner["points"][pid].update(containerId=cid, imageId=image_id)
                atomic(self.receipt, owner)
                self.inspect(owner["points"][pid], pid)
                self.command(["docker", "start", cid])
            owner["status"] = "RUNNING"
            atomic(self.receipt, owner)
            return self.snapshot()
        except Exception as cause:
            failures = []
            for pid, entry in owner["points"].items():
                if "containerId" not in entry:
                    continue
                try:
                    self.inspect(entry, pid)
                    try:
                        raw = self.command(["docker", "logs", "--tail", "20", entry["containerId"]])
                        entry["failureCodes"] = [line for line in raw.decode("ascii", errors="ignore").splitlines()
                                                 if re.fullmatch(r"MONITOR_[A-Z0-9_]+", line)]
                    except Failure:
                        entry["failureCodes"] = ["MONITOR_LOG_UNAVAILABLE"]
                    self.command(["docker", "rm", "-f", entry["containerId"]])
                except Failure:
                    failures.append(pid)
            owner["status"] = "FAILED"
            owner["failureCode"] = str(cause) if isinstance(cause, Failure) else "M405_PROCESS_FAILED"
            owner["cleanupFailures"] = failures
            atomic(self.receipt, owner)
            raise

    def snapshot(self):
        owner = self.load()
        result = {"schema": 1, "runId": owner["runId"], "status": owner["status"], "points": {}}
        for pid, entry in owner["points"].items():
            value = self.inspect(entry, pid)
            if owner["status"] == "RUNNING" and value["status"] != "running":
                fail("M405_PROCESS_DAEMON_NOT_RUNNING")
            result["points"][pid] = dict(self.snapshot_point(pid), containerStatus=value["status"])
        atomic(self.root / "snapshot.json", result)
        return result

    def stop(self):
        owner = self.load()
        for pid, entry in owner["points"].items():
            self.inspect(entry, pid)
            self.command(["docker", "stop", "--time", "20", entry["containerId"]])
            entry["stoppedStateHashes"] = self.state_hashes(pid)
        owner["status"] = "STOPPED"
        atomic(self.receipt, owner)
        return self.snapshot()

    def resume(self):
        owner = self.load()
        if owner["status"] != "STOPPED":
            fail("M405_PROCESS_ORIGINAL_STOPPED_RUN_REQUIRED")
        for pid, entry in owner["points"].items():
            value = self.inspect(entry, pid)
            if value["status"] not in ("exited", "created") or self.state_hashes(pid) != entry["stoppedStateHashes"]:
                fail("M405_PROCESS_RETAINED_STATE_CHANGED")
        for entry in owner["points"].values():
            self.command(["docker", "start", entry["containerId"]])
        owner["status"] = "RUNNING"
        atomic(self.receipt, owner)
        return self.snapshot()


@contextmanager
def action_lock(path):
    fd = os.open(safe(path), os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600)
    try:
        if stat.S_IMODE(os.fstat(fd).st_mode) != 0o600:
            fail("M405_PROCESS_LOCK_UNSAFE")
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        yield
    finally:
        os.close(fd)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("action", choices=("register", "stop", "resume", "snapshot"))
    parser.add_argument("--material", type=Path, default=Path("dist/validation/M4-05/final/ui/monitor-process-material.json"))
    args = parser.parse_args()
    path = args.material.absolute()
    with action_lock(path.parent / "monitor-process-action.lock"):
        result = getattr(Runner(path), args.action)()
    # This result contains IDs/counts/digests only; material and tokens are never printed.
    print(json.dumps(result, sort_keys=True, separators=(",", ":")))


if __name__ == "__main__":
    try:
        main()
    except Failure as error:
        print(str(error) + "; inspect private owned receipt", file=sys.stderr)
        sys.exit(1)
    except (OSError, ValueError, TypeError, KeyError):
        print("M405_PROCESS_FAILED; inspect private owned receipt", file=sys.stderr)
        sys.exit(1)
