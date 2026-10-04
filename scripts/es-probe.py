#!/usr/bin/env python3
"""M0-10 / §10.10: disposable real ES + Filebeat verification, with bounded privileges."""
import argparse
import base64
import datetime
import json
import os
from pathlib import Path
import platform
import re
import secrets
import shutil
import socket
import ssl
import subprocess
import time
import urllib.error
import urllib.request

ROOT = Path(__file__).resolve().parents[1]
CONFIG = ROOT / "deploy/dev/es-probe"
OUTPUT = ROOT / "dist/validation/M0-10"
STREAMS = {"cdn-access": "access", "cdn-stream-access": "stream", "cdn-waf": "waf"}


def denied_actions(output):
    """Only structured authorization failures from this test-output invocation count."""
    actions = set()
    matches = list(re.finditer(r"403 Forbidden: ", output))
    if not matches:
        return actions
    for match in matches:
        try:
            body, _ = json.JSONDecoder().raw_decode(output[match.end():])
            error = body["error"]
            if body["status"] != 403 or error["type"] != "security_exception":
                return set()
            for cause in [error, *error.get("root_cause", [])]:
                action = re.match(r"^action \[([^\]]+)\] is unauthorized for API key id \[", cause["reason"])
                if cause["type"] != "security_exception" or not action:
                    return set()
                actions.add(action[1])
        except (ValueError, KeyError, TypeError):
            return set()
    return actions


class Probe:
    def __init__(self, directory):
        self.directory = directory.resolve()
        if not self.directory.is_relative_to(OUTPUT.resolve()):
            raise ValueError("Probe state must be inside dist/validation/M0-10")
        self.state_path = self.directory / "private.json"
        self.state = json.loads(self.state_path.read_text()) if self.state_path.exists() else {}
        self.report = {"task": "M0-10", "checks": [], "attempts": []}
        self.key_error = None
        self.secrets = []
        if self.state:
            self.secrets.extend([self.state["password"]] + self.state.get("secret_values", []))
            self.secrets.append(base64.b64encode(("elastic:" + self.state["password"]).encode()).decode())

    def save(self):
        self.directory.mkdir(parents=True, exist_ok=True, mode=0o700)
        fd = os.open(self.state_path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
        with os.fdopen(fd, "w") as file:
            json.dump(self.state, file)

    def redact(self, value):
        for secret in sorted(self.secrets, key=len, reverse=True):
            if secret:
                value = value.replace(secret, "[REDACTED]")
        return value

    def command(self, args, *, env=None, timeout=180, check=True):
        result = subprocess.run(args, env=env, capture_output=True, text=True, timeout=timeout)
        result.stdout = self.redact(result.stdout)
        result.stderr = self.redact(result.stderr)
        if check and result.returncode:
            raise RuntimeError(f"{args[0]} failed ({result.returncode}): {result.stdout}{result.stderr}")
        return result

    def environment(self, key=""):
        env = os.environ.copy()
        env.update(CDN_ES_IMAGE=self.state["es_image"], CDN_FILEBEAT_IMAGE=self.state["beat_image"],
                   CDN_ES_PLATFORM="linux/" + self.state["arch"], CDN_ES_PORT="0",
                   CDN_ES_PROBE_DIR=str(self.directory), CDN_ES_PASSWORD=self.state["password"],
                   CDN_ES_CERT_VOLUME=self.state["project"] + "-certs", CDN_ES_NODE_API_KEY=key)
        return env

    def compose(self, *args, key="", check=True):
        return self.command(["docker", "compose", "-p", self.state["project"], "-f",
                             str(CONFIG / "compose.yaml"), *args], env=self.environment(key), check=check)

    def prepare(self):
        if self.state:
            raise RuntimeError("Existing state; run down before prepare")
        arch = os.environ.get("CDN_ES_ARCH", "arm64" if platform.machine() in ("arm64", "aarch64") else "amd64")
        if arch not in ("amd64", "arm64"):
            raise ValueError("ES validation supports amd64 and arm64 only")
        lock = json.loads((CONFIG / "images.lock.json").read_text())
        self.state = {"project": "cdn-go-m010-" + secrets.token_hex(6), "password": secrets.token_urlsafe(32),
                      "arch": arch, "version": lock["version"], "keys": [], "secret_values": []}
        self.secrets.append(self.state["password"])
        self.secrets.append(base64.b64encode(("elastic:" + self.state["password"]).encode()).decode())
        for name, field in (("elasticsearch", "es_image"), ("filebeat", "beat_image")):
            self.state[field] = lock[name]["repository"] + "@" + lock[name][arch]
        self.save()
        for field in ("es_image", "beat_image"):
            image = self.state[field]
            if self.command(["docker", "image", "inspect", image], check=False).returncode:
                self.command(["docker", "pull", "--platform", "linux/" + arch, image], timeout=600)
            details = json.loads(self.command(["docker", "image", "inspect", image]).stdout)[0]
            if details["Architecture"] != arch or image not in details["RepoDigests"]:
                raise RuntimeError("Image platform/digest mismatch; stopped")
        volume = self.state["project"] + "-certs"
        self.command(["docker", "volume", "create", "--label", "cdn-go.probe=" + self.state["project"], volume])
        ca_dir = self.directory / "certs/ca"
        ca_dir.mkdir(parents=True, mode=0o755)
        helper = self.state["project"] + "-cert-init"
        self.state["helper"] = helper
        self.save()
        self.command(["docker", "run", "--name", helper, "--user", "0:0", "--platform", "linux/" + arch,
                      "-v", volume + ":/certs", self.state["es_image"], "bash", "-euc", """
bin/elasticsearch-certutil ca --silent --pem --out /certs/ca.zip
unzip -q /certs/ca.zip -d /certs
bin/elasticsearch-certutil cert --silent --pem --name es --dns es,localhost --ip 127.0.0.1 --ca-cert /certs/ca/ca.crt --ca-key /certs/ca/ca.key --out /certs/es.zip
unzip -q /certs/es.zip -d /certs
rm /certs/ca.zip /certs/es.zip /certs/ca/ca.key
chown -R 1000:0 /certs
find /certs -type d -exec chmod 750 {} +
find /certs -name '*.crt' -exec chmod 644 {} +
chmod 600 /certs/es/es.key
"""])
        self.command(["docker", "cp", helper + ":/certs/ca/ca.crt", str(ca_dir / "ca.crt")])
        self.command(["docker", "rm", helper])
        (self.directory / "logs").mkdir(mode=0o755)
        self.report["platform"] = "linux/" + arch
        self.report["version"] = lock["version"]
        print("Prepared fixed ES/Filebeat", lock["version"], "linux/" + arch)

    def up(self):
        self.compose("up", "-d", "es")
        self.state["address"] = self.compose("port", "es", "9200").stdout.strip()
        self.save()
        deadline = time.monotonic() + 180
        while time.monotonic() < deadline:
            try:
                if self.request("GET", "/")[0] == 200:
                    print("ES HTTPS ready; 1 GiB heap, mmap disabled, loopback port only")
                    return
            except (OSError, urllib.error.URLError):
                pass
            time.sleep(1)
        raise RuntimeError("ES HTTPS startup timed out")

    def request(self, method, path, data=None, *, key=None, raw=False):
        if data is not None and not isinstance(data, bytes):
            data = json.dumps(data).encode()
        headers = {"Content-Type": "application/x-ndjson" if raw else "application/json"}
        if key is None:
            headers["Authorization"] = "Basic " + base64.b64encode(("elastic:" + self.state["password"]).encode()).decode()
        elif key:
            headers["Authorization"] = "ApiKey " + base64.b64encode(key.encode()).decode()
        req = urllib.request.Request("https://" + self.state["address"] + path, data=data, headers=headers, method=method)
        context = ssl.create_default_context(cafile=str(self.directory / "certs/ca/ca.crt"))
        try:
            response = urllib.request.urlopen(req, context=context, timeout=10)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            body = response.read()
            return response.status, json.loads(body) if body else {}

    def expect(self, name, status, method, path, data=None, **kwargs):
        code, body = self.request(method, path, data, **kwargs)
        if code != status:
            # API-key creation responses must never appear in exceptions or logs.
            detail = "" if path.startswith("/_security/api_key") else self.redact(json.dumps(body))
            raise RuntimeError(f"{name}: expected {status}, got {code}: {detail}")
        self.report["checks"].append({"name": name, "status": code})
        return body

    def tls_checks(self):
        root = self.expect("HTTPS version", 200, "GET", "/")
        assert root["version"]["number"] == self.state["version"]
        self.expect("anonymous rejected", 401, "GET", "/", key="")
        host, port = self.state["address"].rsplit(":", 1)
        for name, context, server in (("untrusted CA rejected", ssl.create_default_context(), "localhost"),
                ("wrong hostname rejected", ssl.create_default_context(cafile=str(self.directory / "certs/ca/ca.crt")), "wrong.invalid")):
            with socket.create_connection((host, int(port)), timeout=5) as conn:
                try:
                    with context.wrap_socket(conn, server_hostname=server):
                        pass
                except ssl.SSLCertVerificationError:
                    self.report["checks"].append({"name": name, "result": "rejected"})
                else:
                    raise RuntimeError(name + " unexpectedly succeeded")
        with socket.create_connection((host, int(port)), timeout=5) as conn:
            conn.sendall(b"GET / HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n")
            try:
                body = conn.recv(1024)
            except ConnectionResetError:
                body = b""
            assert b"200 OK" not in body and (not body or b"400" in body)
        self.report["checks"].append({"name": "plaintext HTTP rejected", "result": "rejected"})
        nodes = self.expect("node TLS settings", 200, "GET", "/_nodes/settings?flat_settings=true")
        for node in nodes["nodes"].values():
            settings = node["settings"]
            assert settings["xpack.security.http.ssl.enabled"] == "true"
            assert settings["xpack.security.transport.ssl.enabled"] == "true"
        # ES filters verification_mode from the node-settings response. Check the
        # exact configuration accepted by the live process and its loaded certificates.
        actual = self.compose("exec", "-T", "es", "cat", "/usr/share/elasticsearch/config/elasticsearch.yml").stdout
        assert actual == (CONFIG / "elasticsearch.yml").read_text()
        certificates = self.expect("loaded TLS certificates", 200, "GET", "/_ssl/certificates")
        assert any(item["path"] == "certs/es/es.crt" and item["has_private_key"] for item in certificates)

    def provision(self):
        mappings = json.loads((CONFIG / "templates/mappings.json").read_text())
        for stream in (*STREAMS, "cdn-ban"):
            days = "30d" if stream in ("cdn-waf", "cdn-ban") else "7d"
            policy = {"policy": {"phases": {"hot": {"actions": {"rollover": {"max_age": "1d"}}},
                      "delete": {"min_age": days, "actions": {"delete": {}}}}}}
            self.expect("ILM " + stream, 200, "PUT", "/_ilm/policy/" + stream, policy)
            template = {"index_patterns": [stream], "data_stream": {}, "priority": 501,
                        "template": {"settings": {"number_of_shards": 1, "number_of_replicas": 0,
                        "index.lifecycle.name": stream}, "mappings": mappings}}
            self.expect("template " + stream, 200, "PUT", "/_index_template/" + stream, template)
            self.expect("precreated " + stream, 200, "PUT", "/_data_stream/" + stream)

    def new_key(self, cluster):
        role = {"cluster": cluster, "indices": [{"names": list(STREAMS), "privileges": ["create_doc"]}]}
        status, body = self.request("POST", "/_security/api_key", {"name": "M0-10 ephemeral probe", "expiration": "1h", "role_descriptors": {"node": role}})
        if status != 200:
            self.key_error = body.get("error")
            self.report["attempts"].append({"cluster": cluster, "key_creation_status": status,
                                           "error": body.get("error")})
            return status, None, None
        key = body["id"] + ":" + body["api_key"]
        values = [key, body["id"], body["api_key"], body["encoded"]]
        self.secrets.extend(values)
        self.state["keys"].append(body["id"])
        self.state["secret_values"].extend(values)
        self.save()
        fetched = self.expect("key privileges verified", 200, "GET", "/_security/api_key?id=" + body["id"])
        actual = fetched["api_keys"][0]["role_descriptors"]["node"]
        assert actual["cluster"] == cluster
        assert len(actual["indices"]) == 1
        assert actual["indices"][0]["names"] == list(STREAMS)
        assert actual["indices"][0]["privileges"] == ["create_doc"]
        assert not actual.get("applications") and not actual.get("run_as")
        return status, key, role

    def fixtures(self):
        self.expected = {}
        for stream, filename in STREAMS.items():
            event = {"@timestamp": datetime.datetime.now(datetime.timezone.utc).isoformat(timespec="milliseconds"),
                     "request_id": self.state["project"] + "-" + filename, "node_id": 9007199254740993}
            if stream != "cdn-stream-access":
                event.update(host="example.invalid", uri="/M0-10", client_ip="192.0.2.10", user_id=42, site_id=1)
            if stream == "cdn-access":
                event.update(status=200, bytes_sent=128)
            if stream == "cdn-waf":
                event.update(action="deny", module="libinjection", attack_type="sqli")
            self.expected[stream] = event
            (self.directory / "logs" / (filename + ".json")).write_text(json.dumps(event) + "\n")

    def beat(self, cluster, key):
        config = self.compose("run", "--rm", "--no-deps", "filebeat", "filebeat", "test", "config", "--strict.perms=false", "-c", "/probe/filebeat.yml", key=key)
        assert "Config OK" in config.stdout + config.stderr
        output = self.compose("run", "--rm", "--no-deps", "filebeat", "filebeat", "test", "output", "--strict.perms=false", "-c", "/probe/filebeat.yml", key=key, check=False)
        label = "create_doc_only" if not cluster else "monitor_main" if cluster == ["cluster:monitor/main"] else "monitor"
        self.compose("up", "-d", "--force-recreate", "filebeat", key=key)
        success = False
        deadline = time.monotonic() + (15 if output.returncode else 75)
        while time.monotonic() < deadline:
            counts = [self.request("GET", "/" + stream + "/_count")[1].get("count", 0) for stream in STREAMS]
            if counts == [1, 1, 1]:
                success = True
                break
            time.sleep(1)
        logs = self.compose("logs", "--no-color", "filebeat").stdout
        self.compose("stop", "filebeat")
        self.compose("rm", "-f", "filebeat")
        evidence = self.redact(output.stdout + output.stderr + "\n" + logs)
        (self.directory / (label + "-filebeat.txt")).write_text(evidence)
        self.report["attempts"].append({"cluster": cluster, "indices": ["create_doc"],
                                       "test_output_exit": output.returncode, "real_filebeat_ingested": success,
                                       "evidence": label + "-filebeat.txt"})
        if success and output.returncode:
            raise RuntimeError("Filebeat ingested but test output failed; investigate")
        # Service logs are evidence only, never input to privilege selection.
        return success, output.stdout + output.stderr

    def verify(self):
        self.report.update(platform="linux/" + self.state["arch"], version=self.state["version"])
        self.tls_checks()
        self.provision()
        self.fixtures()
        final_key = None
        for cluster in ([], ["cluster:monitor/main"], ["monitor"]):
            status, key, role = self.new_key(cluster)
            if status != 200:
                reason = json.dumps(self.key_error).lower()
                if (cluster == ["cluster:monitor/main"] and status == 400
                        and "unknown cluster privilege" in reason and "cluster:monitor/main" in reason):
                    continue
                raise RuntimeError("API key creation failed: " + str(status))
            success, evidence = self.beat(cluster, key)
            if success:
                final_key = key
                self.report["final_role"] = role
                break
            if not cluster:
                if denied_actions(evidence) != {"cluster:monitor/main"}:
                    raise RuntimeError("create_doc-only failed for an unexpected reason; no privilege expansion")
                print("create_doc-only: actual Filebeat rejected (403 cluster:monitor/main); applying approved fallback")
            elif cluster == ["cluster:monitor/main"]:
                actions = denied_actions(evidence)
                if not actions or not all(action.startswith("cluster:monitor/") for action in actions):
                    raise RuntimeError("Unapproved denied action; STOP without privilege expansion")
                self.report["monitor_fallback_actions"] = sorted(actions)
                print("Accepted main action still lacks cluster read-only actions; applying U-007 monitor fallback:", sorted(actions))
            else:
                raise RuntimeError("Approved cluster privilege insufficient; STOP and ask owner")
        if not final_key:
            raise RuntimeError("No approved privilege combination worked")
        self.check_documents(final_key)
        self.negative_checks(final_key)
        self.report["result"] = "PASS"
        self.write_report()
        print("ES TLS + real Filebeat data streams + least-privilege negatives: PASS")
        print("Final cluster privileges:", self.report["final_role"]["cluster"])

    def check_documents(self, key):
        self.documents = {}
        for stream, expected in self.expected.items():
            data = self.expect("real data stream " + stream, 200, "GET", "/_data_stream/" + stream)["data_streams"][0]
            assert data["name"] == stream and len(data["indices"]) == 1
            index = data["indices"][0]["index_name"]
            assert index.startswith(".ds-" + stream + "-")
            result = self.expect("Filebeat document " + stream, 200, "GET", "/" + stream + "/_search")["hits"]
            assert result["total"]["value"] == 1
            doc = result["hits"][0]
            self.documents[stream] = doc
            assert doc["_index"] == index and doc["_id"] == expected["request_id"]
            for field, value in expected.items():
                if field == "@timestamp":
                    parsed = datetime.datetime.fromisoformat(doc["_source"][field].replace("Z", "+00:00"))
                    assert parsed == datetime.datetime.fromisoformat(value)
                else:
                    assert doc["_source"][field] == value, field
            assert doc["_source"]["agent"]["type"] == "filebeat"
            assert doc["_source"]["agent"]["version"] == self.state["version"]
            self.report.setdefault("documents", {})[stream] = {
                "count": result["total"]["value"], "index": index, "id": doc["_id"],
                "expected_fields_verified": expected, "filebeat_version": self.state["version"]}
            fields = self.expect("mapped types " + stream, 200, "GET", "/" + stream + "/_field_caps?fields=@timestamp,node_id,client_ip")["fields"]
            assert "date" in fields["@timestamp"] and "long" in fields["node_id"]
            assert "ip" in fields["client_ip"]
            duplicate = dict(expected, node_id=1)
            self.expect("duplicate create preserves data " + stream, 409, "PUT", "/" + stream + "/_create/" + expected["request_id"], duplicate, key=key)
            original = self.expect("duplicate original " + stream, 200, "GET", "/" + index + "/_doc/" + expected["request_id"])
            assert original["_source"]["node_id"] == 9007199254740993
            doc["_seq_no"], doc["_primary_term"] = original["_seq_no"], original["_primary_term"]

    def negative_checks(self, key):
        # M0-10: valid requests against actual documents must fail authorization (not validation).
        timestamp = {"@timestamp": datetime.datetime.now(datetime.timezone.utc).isoformat(timespec="milliseconds")}
        doc = self.documents["cdn-access"]
        index, doc_id = doc["_index"], doc["_id"]
        path = "/" + index
        changed = dict(doc["_source"], node_id=1)
        # A valid backing-index overwrite requires CAS; otherwise ES returns 400
        # before authorization, which cannot prove the create_doc boundary.
        overwrite = path + "/_doc/" + doc_id + f'?if_seq_no={doc["_seq_no"]}&if_primary_term={doc["_primary_term"]}'
        metadata = self.expect("monitor sees cluster state metadata", 200, "GET", "/_cluster/state/metadata?filter_path=metadata.indices.*.state", key=key)
        assert index in metadata["metadata"]["indices"]
        nodes = self.expect("monitor sees node statistics", 200, "GET", "/_nodes/stats?filter_path=nodes.*.name,nodes.*.jvm.mem.heap_used_in_bytes", key=key)
        assert nodes["nodes"] and all("heap_used_in_bytes" in node["jvm"]["mem"] for node in nodes["nodes"].values())
        for name, method, path, body in [
            ("read denied", "GET", "/cdn-access/_search", None),
            ("get document denied", "GET", path + "/_doc/" + doc_id, None),
            ("update denied", "POST", path + "/_update/" + doc_id, {"doc": {"node_id": 2}}),
            ("index overwrite denied", "PUT", overwrite, changed),
            ("delete denied", "DELETE", path + "/_doc/" + doc_id, None),
            ("delete data stream denied", "DELETE", "/_data_stream/cdn-access", None),
            ("other existing stream denied", "PUT", "/cdn-ban/_create/test", timestamp),
            ("unknown stream denied", "PUT", "/cdn-unknown/_create/test", timestamp),
            ("template creation denied", "PUT", "/_index_template/cdn-forbidden", {"index_patterns": ["cdn-forbidden"]}),
            ("template modification denied", "PUT", "/_index_template/cdn-access", {"index_patterns": ["cdn-access"], "data_stream": {}}),
            ("index creation denied", "PUT", "/cdn-forbidden-index", {}),
            ("ILM modification denied", "PUT", "/_ilm/policy/cdn-access", {"policy": {"phases": {"delete": {"min_age": "1d", "actions": {"delete": {}}}}}}),
            ("stream creation denied", "PUT", "/_data_stream/cdn-forbidden", None),
        ]:
            denied = self.expect(name, 403, method, path, body, key=key)
            assert denied["error"]["type"] == "security_exception", name
        bulk = (json.dumps({"index": {"_index": index, "_id": doc_id,
                 "if_seq_no": doc["_seq_no"], "if_primary_term": doc["_primary_term"]}}) + "\n" + json.dumps(changed) + "\n").encode()
        code, body = self.request("POST", "/_bulk", bulk, key=key, raw=True)
        if code == 200:
            assert body["errors"] and len(body["items"]) == 1
            result = body["items"][0]["index"]
            assert result["status"] == 403 and result["error"]["type"] == "security_exception"
        else:
            assert code == 403 and body["error"]["type"] == "security_exception"
        self.report["checks"].append({"name": "bulk index overwrite denied", "status": 403, "http_status": code})
        original = self.expect("all denied writes preserve original", 200, "GET", "/" + index + "/_doc/" + doc_id)
        assert original["_source"] == doc["_source"]
        self.expect("denied deletion preserves stream", 200, "GET", "/_data_stream/cdn-access")

    def write_report(self):
        self.directory.mkdir(parents=True, exist_ok=True, mode=0o700)
        (self.directory / "report.json").write_text(self.redact(json.dumps(self.report, indent=2)) + "\n")

    def down(self):
        project = self.state.get("project", "")
        if not re.fullmatch(r"cdn-go-m010-[0-9a-f]{12}", project):
            raise RuntimeError("Refusing cleanup without a valid owned probe identity")
        if self.state.get("address") and self.state.get("keys"):
            try:
                code, body = self.request("DELETE", "/_security/api_key", {"ids": self.state["keys"]})
                if code != 200 or body.get("error_count", 0):
                    raise RuntimeError(f"Ephemeral key invalidation returned HTTP {code} or per-key errors")
            except Exception as error:
                # Continue cleanup: destroying this probe's ES data volume also
                # destroys every ephemeral key. Retain state if resource cleanup fails.
                print("Key invalidation failed; continuing owned resource cleanup:", self.redact(str(error)))
        result = self.compose("down", "--volumes", "--remove-orphans", check=False)
        self.command(["docker", "rm", "-f", project + "-cert-init"], check=False)
        volume = project + "-certs"
        inspected = self.command(["docker", "volume", "inspect", volume], check=False)
        if inspected.returncode == 0:
            labels = json.loads(inspected.stdout)[0].get("Labels", {})
            if labels.get("cdn-go.probe") != project:
                raise RuntimeError("Refusing to remove an unowned certificate volume")
            self.command(["docker", "volume", "rm", volume])
        if result.returncode:
            raise RuntimeError("Probe cleanup failed; private state retained for retry")
        self.state_path.unlink(missing_ok=True)
        for directory in ("certs", "logs"):
            shutil.rmtree(self.directory / directory, ignore_errors=True)
        print("Removed this probe's containers, keys, certificate volume and data volume")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("action", choices=("prepare", "up", "verify", "down", "all"))
    parser.add_argument("--directory", type=Path)
    args = parser.parse_args()
    directory = args.directory or Path(os.environ.get("CDN_ES_PROBE_DIR", OUTPUT / ("run-" + secrets.token_hex(6) if args.action == "all" else "manual")))
    probe = Probe(directory)
    if args.action != "all":
        getattr(probe, args.action)()
        return
    try:
        probe.prepare()
        probe.up()
        probe.verify()
    except Exception:
        probe.report["result"] = "FAIL"
        probe.write_report()
        if probe.state:
            logs = probe.compose("logs", "--no-color", check=False)
            (probe.directory / "failure-services.txt").write_text(probe.redact(logs.stdout + logs.stderr))
        raise
    finally:
        if probe.state:
            probe.down()
        print("Validation records:", probe.directory)


if __name__ == "__main__":
    main()
