#!/usr/bin/env python3
"""M4-06 controlled website fixture; never connects to production services/data.

Build with `build --out DIR`; create an explicitly named fresh five-container
group with `create --work DIR --group NAME --runtime ARCHIVE --runtime-sha SHA
--native FILE --linux FILE`; then `verify --work DIR`, `stop --work DIR`, and
`reuse --work DIR`. Successful checkpoints are retained and not replayed.
"""
import argparse
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import time
import urllib.error
import urllib.request

REPO = Path(__file__).resolve().parents[2]
ROLES = ("origin", "l2a", "l2b", "l1a", "l1b")
IDS = {"origin": 30, "l2a": 8, "l2b": 9, "l1a": 7, "l1b": 17}


def digest(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def save(path, value):
    path = Path(path)
    temporary = path.with_suffix(path.suffix + ".new")
    temporary.write_text(json.dumps(value, indent=2, ensure_ascii=False) + "\n")
    temporary.chmod(0o600)
    temporary.replace(path)


def command(args, log=None, env=None):
    result = subprocess.run([str(value) for value in args], text=True, capture_output=True, env=env)
    if log:
        Path(log).write_text(result.stdout + result.stderr)
        Path(log).chmod(0o600)
    if result.returncode:
        raise RuntimeError(f"command failed ({result.returncode}): {args[0]}; log={log}; {result.stderr[-1200:]}")
    return result.stdout.strip()


def build(args):
    output = args.out.resolve()
    output.mkdir(parents=True, exist_ok=True)
    env = os.environ.copy()
    for system, filename in ((sys.platform, "l2-fixture-native"), ("linux", "l2-fixture-linux")):
        local = env.copy()
        local.update(CGO_ENABLED="0", GOARCH="amd64" if system == "linux" else os.uname().machine)
        local["GOARCH"] = {"arm64": "arm64", "aarch64": "arm64", "x86_64": "amd64"}.get(local["GOARCH"], local["GOARCH"])
        local["GOOS"] = "darwin" if system == "darwin" else "linux"
        command(["go", "-C", REPO / "agent", "build", "-o", output / filename,
                 "./internal/integration/l2-fixture"], output / (filename + ".build.log"), local)
    save(output / "build.json", {name: digest(output / name) for name in ("l2-fixture-native", "l2-fixture-linux")})
    print("BUILD_OK", output, flush=True)


def manifest(work):
    return json.loads((work / "manifest.json").read_text())


def create(args):
    work = args.work.resolve()
    if work.exists():
        raise RuntimeError("fresh edge group already exists: " + str(work))
    if not re.fullmatch(r"m406-[a-z0-9][a-z0-9-]{3,45}", args.group):
        raise RuntimeError("group must be an explicit unique m406- name")
    archive = args.runtime.resolve()
    if digest(archive) != args.runtime_sha:
        raise RuntimeError("pinned runtime archive SHA256 mismatch")
    work.mkdir(parents=True, mode=0o700)
    (work / "material").mkdir(mode=0o700)
    (work / "inputs").mkdir(mode=0o700)
    (work / "evidence").mkdir(mode=0o700)
    (work / "logs").mkdir(mode=0o700)
    binary = work / "l2-fixture"
    binary.write_bytes(args.linux.read_bytes())
    binary.chmod(0o700)
    command([args.native.resolve(), "prepare", work / "material"], work / "logs/material.log")
    image = next(row["image"] for row in json.loads((REPO / "edge/images.lock.json").read_text())["runtime_matrix"]
                 if row["name"] == "ubuntu:24.04")
    network = args.group + "-network"
    network_id = command(["docker", "network", "create", "--label", "task=M4-06", "--label", "run_id=" + args.group, network])
    network_data = json.loads(command(["docker", "network", "inspect", network_id]))[0]
    subnet = next(ipaddress.ip_network(row["Subnet"]) for row in network_data["IPAM"]["Config"]
                  if ipaddress.ip_network(row["Subnet"]).version == 4)
    offsets = {"l1a": 10, "l1b": 11, "l2a": 20, "l2b": 21, "origin": 30}
    ips = {role: str(subnet.network_address + offset) for role, offset in offsets.items()}
    value = {"schema": 1, "task": "M4-06", "group": args.group, "work": str(work), "image": image,
             "network": {"id": network_id, "name": network, "subnet": str(subnet)}, "ips": ips,
             "runtime": {"path": str(archive), "sha256": args.runtime_sha}, "binary_sha256": digest(binary),
             "created_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()), "containers": {}}
    save(work / "manifest.json", value)
    for role in ROLES:
        source = {"Role": role, "ID": IDS[role], "MainIP": ips[role], "OriginIP": ips["origin"],
                  "L1": [{"id": str(IDS[name]), "ips": [ips[name]]} for name in ("l1a", "l1b")],
                  "L2": [{"id": str(IDS[name]), "main_ip": ips[name], "probe_port": 18080, "available": True}
                         for name in ("l2a", "l2b")]}
        save(work / "inputs" / (role + ".json"), source)
        (work / role).mkdir(mode=0o700)
        container = command(["docker", "create", "--platform", "linux/amd64", "--name", args.group + "-" + role,
                             "--label", "task=M4-06", "--label", "run_id=" + args.group, "--label", "component=edge-" + role,
                             "--network", network, "--ip", ips[role], "--ulimit", "nofile=131072:131072",
                             "-p", "127.0.0.1::19090", "-v", str(work) + ":/fixture",
                             "-v", str(archive) + ":/package.tar.gz:ro", image, "sh", "-c",
                             "mkdir -p /runtime && tar -xzf /package.tar.gz -C /runtime && exec /fixture/l2-fixture "
                             + "/fixture/inputs/" + role + ".json /fixture/" + role])
        value["containers"][role] = {"id": container, "name": args.group + "-" + role}
        save(work / "manifest.json", value)
    start(work)


def start(work):
    value = manifest(work)
    for role in ROLES:
        item = value["containers"][role]
        status = json.loads(command(["docker", "inspect", item["id"]]))[0]
        if status["Config"]["Labels"].get("run_id") != value["group"]:
            raise RuntimeError("container ownership mismatch")
        if not status["State"]["Running"]:
            command(["docker", "start", item["id"]])
        status = json.loads(command(["docker", "inspect", item["id"]]))[0]
        item["control"] = "http://127.0.0.1:" + status["NetworkSettings"]["Ports"]["19090/tcp"][0]["HostPort"]
        save(work / "manifest.json", value)
        # The L2 control server starts only after its native runtime and probe
        # listener are ready. Do not start an L1 before both dependencies.
        def ready():
            try:
                return api(value, role, "/status")
            except OSError:
                state = json.loads(command(["docker", "inspect", value["containers"][role]["id"]]))[0]["State"]
                if state["Status"] == "exited":
                    command(["docker", "logs", value["containers"][role]["id"]], work / "logs" / (role + ".startup-failed.log"))
                    raise RuntimeError("fixture exited: " + role + "; retained startup-failed.log")
                raise
        await_value(ready, lambda response: response.get("role") == role, 100, "ready:" + role)
    print("GROUP_READY", value["group"], flush=True)


def api(value, role, path, data=None, allow_error=False):
    body = json.dumps(data).encode() if data is not None else None
    req = urllib.request.Request(value["containers"][role]["control"] + path, data=body,
                                 headers={"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=15) as response:
            result = response.read().decode()
            return result if path == "/access" else json.loads(result)
    except urllib.error.HTTPError as error:
        result = json.loads(error.read())
        if allow_error:
            return result
        raise AssertionError(f"{role}{path}: {result}") from error


def await_value(read, valid, timeout, label, transitions=None):
    deadline, previous, last = time.monotonic() + timeout, None, None
    while time.monotonic() < deadline:
        try:
            last = read()
            if transitions is not None and last != previous:
                transitions.append({"at": time.time(), "value": last})
                previous = last
            if valid(last):
                return last
        except (OSError, ValueError) as error:
            last = str(error)
        time.sleep(0.25)
    raise AssertionError(f"timeout {label}: {last}")


def apply_scenario(value, roles, scenario):
    return {role: api(value, role, "/apply", {"Scenario": scenario}) for role in roles
            if api(value, role, "/status")["scenario"] != scenario}


def fetch(value, target="l1a", path="/probe", scheme="http", port=None, method="GET", source="origin", headers=None, host=None):
    result = api(value, source, "/request", {"Target": value["ips"][target], "Scheme": scheme,
                 "Port": port or (443 if scheme == "https" else 80), "Host": host or "site.test.invalid", "Path": path,
                 "Method": method, "Headers": headers or {}})
    result["origin"] = json.loads(result["Body"]) if result["Status"] == 200 and result["Body"] else None
    return result


def via(result):
    return result["Headers"].get("Via", [""])[0]


def assert_origin(result, peer=None, scheme="http", host="origin.test.invalid:8080"):
    assert result["Status"] == 200, result
    observed = result["origin"]
    assert observed["scheme"] == scheme and observed["host"] == host, observed
    if scheme == "https":
        assert observed["sni"] == "origin.test.invalid", observed
    if peer:
        assert observed["peer"].split(":")[0] == peer, observed
    for name in ("X-Cdn-L1", "X-Cdn-Client-Ip", "X-Cdn-Request-Method", "X-Cdn-Cache-Bypass", "X-Cache-Status", "Via"):
        assert name not in observed["headers"], observed


def healthy(value, ids=("8", "9"), available=True):
    current = {role: api(value, role, "/status")["health"] for role in ("l1a", "l1b")}
    return current, all(bool(current[role].get(node, {}).get("available")) == available for role in current for node in ids)


def wait_health(value, ids=("8", "9"), available=True, transitions=None):
    return await_value(lambda: healthy(value, ids, available), lambda result: result[1], 45,
                       f"health {ids}={available}", transitions)[0]


def checkpoint(work, name, perform):
    path = work / "checkpoints.json"
    completed = json.loads(path.read_text()) if path.exists() else {}
    if name in completed:
        print("CHECKPOINT_RETAINED", name, flush=True)
        return
    print("STAGE_START", name, flush=True)
    result = perform()
    evidence = work / "evidence" / (name + ".json")
    save(evidence, result)
    completed[name] = {"sha256": digest(evidence), "at": time.time()}
    save(path, completed)
    print("STAGE_PASS", name, flush=True)


def verify(work):
    value = manifest(work)

    def warm():
        changes = []
        state = wait_health(value, transitions=changes)
        return {"health": state, "transitions": changes}
    checkpoint(work, "01_initial_three_successes", warm)
    wait_health(value)

    def rejected_sni():
        results = []
        for role in ("l1a", "l1b", "l2a", "l2b"):
            for port in (443, 8444):
                for missing in (False, True):
                    result = api(value, "origin", "/request", {"Target": value["ips"][role], "Port": port,
                                "Scheme": "https", "TLSReject": True, "NoSNI": missing})
                    assert result["Body"] == "TLS_REJECTED_FATAL_UNRECOGNIZED_NAME_112", result
                    results.append({"role": role, "port": port, "missing_sni": missing, "result": result})
        return results
    checkpoint(work, "01b_all_https_ports_missing_unknown_sni", rejected_sni)

    def rr():
        apply_scenario(value, ("l1a", "l1b", "l2a", "l2b"), "rr")
        proof = {}
        for role in ("l1a", "l1b"):
            results = [fetch(value, role, f"/rr?request={number}") for number in range(64)]
            counts = {"8": 0, "9": 0}
            for response in results:
                assert_origin(response)
                node = via(response).split("L2:")[-1]
                assert node in counts, response
                counts[node] += 1
            assert counts == {"8": 16, "9": 48}, counts
            logs = [json.loads(line) for line in api(value, role, "/access").splitlines() if line]
            current_version = str(api(value, role, "/status")["version"])
            traffic = [row for row in logs if row["uri_path"] == "/rr" and row["config_version"] == current_version]
            workers = sorted({row["worker_pid"] for row in traffic})
            assert len(workers) == 2, workers
            assert all(row["upstream_addr"] in (value["ips"]["l2a"] + ":80", value["ips"]["l2b"] + ":80") for row in traffic)
            proof[role] = {"counts": counts, "workers": workers, "requests": results}
        return proof
    checkpoint(work, "02_weighted_rr_workers_and_main_ip", rr)

    def hash_routes():
        apply_scenario(value, ("l1a", "l1b"), "hash")
        proof = []
        for scheme, port, path in (("http", 80, "/a%2Fb?b=2&a=1"), ("https", 443, "/a%2fb?a=1&b=2"),
                                   ("http", 8081, "/a?x=1&x=2"), ("https", 8444, "/a?x=2&x=1")):
            parts = (scheme, "site.test.invalid", str(port), path)
            key = "".join(str(len(part)) + ":" + part for part in parts)
            slot = int(hashlib.sha256(key.encode()).hexdigest()[:13], 16) % 4
            expected = "8" if slot == 0 else "9"
            results = [fetch(value, role, path, scheme, port, host="Site.TEST.invalid.:" + str(port))
                       for role in ("l1a", "l1b") for _ in range(16)]
            assert all(via(item).endswith("L2:" + expected) for item in results), (key, results)
            for result in results:
                assert_origin(result)
            proof.append({"key": key, "expected": expected, "requests": results})
        return proof
    checkpoint(work, "03_url_hash_raw_scheme_host_port_two_l1", hash_routes)

    def caches():
        apply_scenario(value, ("l1a", "l1b", "l2a", "l2b"), "cache_only")
        # Select one L2 for the cache fixture to make its retained object deterministic.
        first = fetch(value, path="/cache?case=m406-cache")
        second = fetch(value, path="/cache?case=m406-cache")
        assert_origin(first)
        assert "L2:" in via(first) and via(second) == "L1:7", (first, second)
        assert second["Headers"]["X-Cache-Status"] == ["HIT from L1:7"], second
        time.sleep(3.1)
        # RR can choose another L2 on the next MISS; seed both L2 objects before asserting the retained HIT.
        third = fetch(value, path="/cache?case=m406-cache")
        time.sleep(3.1)
        fourth = fetch(value, path="/cache?case=m406-cache")
        assert fourth["Headers"]["X-Cache-Status"][0].startswith("HIT from L2:"), fourth
        checks = []
        for path, method in (("/cache?case=post", "POST"), ("/not-cache?case=cache-only", "GET"),
                             ("/cache?skip=yes", "GET")):
            result = fetch(value, path=path, method=method)
            assert_origin(result, value["ips"]["l1a"])
            assert via(result) == "L1:7", result
            checks.append(result)
        uncache = [fetch(value, path="/uncache?case=response-no-store") for _ in range(2)]
        assert all("MISS from L2:" in result["Headers"]["X-Cache-Status"][0] for result in uncache), uncache
        apply_scenario(value, ("l1a", "l1b"), "cache_global")
        global_results = [fetch(value, path="/not-cache?case=global", method=method) for method in ("GET", "POST")]
        assert all("L2:" in via(result) for result in global_results), global_results
        head = fetch(value, path="/cache?case=head", method="HEAD")
        assert head["Status"] == 200 and "L2:" in via(head), head
        return {"first": first, "local_hit": second, "third": third, "l2_hit": fourth,
                "cache_only_bypass": checks, "response_no_store": uncache, "global": global_results, "head": head}
    checkpoint(work, "04_cache_qualification_native_hits_modes", caches)

    def trust():
        metadata = {"X-CDN-Client-IP": value["ips"]["origin"], "X-CDN-Request-Method": "GET", "X-CDN-Cache-Bypass": "1"}
        forged = {**metadata, "X-CDN-L1": "7", "X-Forwarded-For": value["ips"]["l1a"], "X-Cache-Status": "HIT from L2:999", "Via": "L2:999"}
        rogue = fetch(value, "l2a", "/trust?case=rogue", headers=forged)
        wrong = fetch(value, "l2a", "/trust?case=wrong-id", source="l1a", headers={**metadata, "X-CDN-L1": "17"})
        trusted = fetch(value, "l2a", "/trust?case=trusted", source="l1a", headers={**metadata, "X-CDN-L1": "7"})
        malformed = fetch(value, "l2a", "/trust?case=malformed", source="l1a",
                          headers={**metadata, "X-CDN-L1": "7", "X-CDN-Client-IP": "192.000.2.7"})
        overwritten = fetch(value, "l1a", "/trust?case=overwritten", headers=forged)
        assert rogue["Status"] == 403 and wrong["Status"] == 403, (rogue, wrong)
        assert malformed["Status"] == 403, malformed
        assert_origin(trusted)
        assert_origin(overwritten)
        assert via(trusted) == "L2:8" and via(overwritten).startswith("L1:7, L2:"), (trusted, overwritten)
        assert "999" not in str(overwritten["Headers"]), overwritten
        return {"rogue_xff": rogue, "wrong_id": wrong, "malformed_ip": malformed, "trusted": trusted, "l1_overwrite": overwritten}
    checkpoint(work, "05_real_tcp_peer_id_and_forged_headers", trust)

    def cache_inputs():
        apply_scenario(value, ("l1a", "l1b", "l2a", "l2b"), "cache_inputs")
        proof = {}
        forged = {"X-CDN-Client-IP": value["ips"]["l1a"], "X-CDN-Request-Method": "POST", "X-CDN-Cache-Bypass": "0"}
        for path in ("/ip-cache", "/var-cache", "/auth-cache", "/head-bypass"):
            headers = dict(forged)
            if path == "/auth-cache":
                headers["Authorization"] = "TEST_ONLY_BYPASS"
            method = "HEAD" if path == "/head-bypass" else "GET"
            requests = [fetch(value, path=path + "?stage=cache-inputs", method=method, headers=headers) for _ in range(2)]
            assert all(item["Headers"]["X-Cache-Status"] == ["MISS from L2:9, MISS from L1:7"] for item in requests), requests
            if method != "HEAD":
                assert requests[0]["origin"]["sequence"] != requests[1]["origin"]["sequence"], requests
                for item in requests:
                    assert_origin(item)
            proof[path] = requests
        # A rule matching GET must not bypass the original HEAD merely because
        # the native L1 cache turns the upstream method into GET.
        head = fetch(value, path="/head-cache?stage=cache-inputs", method="HEAD")
        time.sleep(3.1)
        head_after = fetch(value, path="/head-cache?stage=cache-inputs", method="HEAD")
        assert head_after["Headers"]["X-Cache-Status"] == ["HIT from L2:9, MISS from L1:7"], head_after
        first = fetch(value, path="/ip-match?stage=cache-inputs")
        time.sleep(3.1)
        after = fetch(value, path="/ip-match?stage=cache-inputs")
        assert after["Headers"]["X-Cache-Status"] == ["HIT from L2:9, MISS from L1:7"], after
        proof["head_original_method"] = [head, head_after]
        proof["remote_addr_does_not_become_peer"] = [first, after]
        ipv6 = [fetch(value, "l2b", "/ipv6-cache?stage=cache-inputs", source="l1a", headers={
                "X-CDN-L1": "7", "X-CDN-Client-IP": "2001:db8::7", "X-CDN-Request-Method": "GET",
                "X-CDN-Cache-Bypass": "0"}) for _ in range(2)]
        assert all(item["Status"] == 200 and item["Headers"]["X-Cache-Status"] == ["MISS from L2:9"] for item in ipv6), ipv6
        assert ipv6[0]["origin"]["sequence"] != ipv6[1]["origin"]["sequence"], ipv6
        proof["canonical_ipv6_visitor_input"] = ipv6
        proof["origin_observations"] = [row for row in api(value, "origin", "/observations") if "stage=cache-inputs" in row["path"]]
        return proof
    checkpoint(work, "05b_original_ip_variables_head_cache_inputs", cache_inputs)

    def tls():
        apply_scenario(value, ("l1a", "l1b", "l2a", "l2b"), "origin_https")
        results = [fetch(value, scheme=scheme, port=port, path="/tls?entry=" + str(port))
                   for scheme, port in (("https", 443), ("http", 80), ("https", 8444))]
        for result in results:
            assert_origin(result, scheme="https", host="origin.test.invalid:8443")
            assert "L2:" in via(result), result
        apply_scenario(value, ("l1a",), "single")
        apply_scenario(value, ("l2b",), "bad_cert")
        rejected = fetch(value, scheme="https", path="/tls?case=untrusted-l2")
        assert rejected["Status"] == 502 and via(rejected) == "L1:7", rejected
        apply_scenario(value, ("l2a", "l2b"), "rr")
        restored = fetch(value, scheme="https", path="/tls?case=restored")
        assert_origin(restored)
        return {"entry_and_final_tls": results, "untrusted_l2_rejected": rejected, "restored": restored}
    checkpoint(work, "06_entry_final_tls_and_verified_ca", tls)

    def conditions():
        apply_scenario(value, ("l1a", "l1b"), "conditional")
        initial = fetch(value, path="/condition?case=healthy")
        assert via(initial) == "L1:7, L2:9", initial
        apply_scenario(value, ("l1a",), "conditional_disabled")
        disabled = fetch(value, path="/condition?case=disabled")
        assert_origin(disabled, value["ips"]["l1a"])
        assert via(disabled) == "L1:7", disabled
        apply_scenario(value, ("l1a",), "conditional")
        api(value, "l2b", "/probe", {"Enabled": False})
        failed, recovered = [], []
        down = wait_health(value, ("9",), False, failed)
        direct = fetch(value, path="/condition?case=failed")
        assert_origin(direct, value["ips"]["l1a"])
        assert via(direct) == "L1:7" and down["l1a"]["8"]["available"], (direct, down)
        api(value, "l2b", "/probe", {"Enabled": True})
        up = wait_health(value, ("9",), True, recovered)
        resumed = fetch(value, path="/condition?case=recovered")
        assert via(resumed) == "L1:7, L2:9", resumed
        assert any(not item["value"][0]["l1a"]["9"]["available"] and item["value"][0]["l1a"]["9"]["successes"] in (1, 2) for item in recovered), recovered
        return {"initial": initial, "disabled": disabled, "down": down, "direct": direct,
                "failures": failed, "recovery": recovered, "up": up, "resumed": resumed}
    checkpoint(work, "07_condition_pool_three_failures_three_successes", conditions)

    def all_down():
        apply_scenario(value, ("l1a", "l1b"), "rr")
        for role in ("l2a", "l2b"):
            api(value, role, "/probe", {"Enabled": False})
        failed, recovered = [], []
        down = wait_health(value, available=False, transitions=failed)
        direct = fetch(value, path="/all-down")
        assert_origin(direct, value["ips"]["l1a"])
        assert via(direct) == "L1:7", direct
        for role in ("l2a", "l2b"):
            api(value, role, "/probe", {"Enabled": True})
        up = wait_health(value, transitions=recovered)
        result = fetch(value, path="/all-restored")
        assert "L2:" in via(result), result
        return {"failures": failed, "down": down, "direct": direct, "recovery": recovered, "up": up, "resumed": result}
    checkpoint(work, "08_all_l2_down_direct_origin_restore", all_down)

    def versions():
        before = api(value, "l2a", "/status")
        recursive = api(value, "l2a", "/apply", {"Scenario": "recursive"}, allow_error=True)
        stream = api(value, "l2a", "/apply", {"Scenario": "stream"}, allow_error=True)
        syntax = api(value, "l2a", "/apply", {"Scenario": "syntax_failure"}, allow_error=True)
        after = api(value, "l2a", "/status")
        assert "error" in recursive and before["version"] == after["version"] and before["installation_id"] == after["installation_id"]
        assert "error" in stream and "error" in syntax, (stream, syntax)
        apply_scenario(value, ("l1b", "l2a"), "empty")
        empty = fetch(value, "l1b", "/empty")
        assert empty["Status"] == 404, empty
        apply_scenario(value, ("l1b", "l2a"), "rr")
        wait_health(value)
        restored = fetch(value, "l1b", "/schema-restored")
        assert "L2:" in via(restored), restored
        return {"before": before, "recursive_rejected": recursive, "stream_rejected": stream,
                "native_syntax_rolled_back": syntax, "after": after, "v1_default": empty, "v2_restored": restored}
    checkpoint(work, "09_v1_v2_and_recursive_rejection", versions)
    statuses = {role: api(value, role, "/status") for role in ROLES}
    save(work / "final-status.json", statuses)
    save(work / "protected.json", protected(work))
    (work / "SUCCESS").write_text("M4-06 real runtime scenarios passed; controlled website fixture only.\n")
    collect(work)
    print("RUNTIME_SUCCESS", value["group"], flush=True)


def protected(work):
    paths = []
    for role in ("l1a", "l1b", "l2a", "l2b"):
        paths.extend((work / role / "agent").rglob("identity.json"))
        paths.append(work / role / "agent/conf/credential")
        paths.append(work / role / "agent/state/local-key.json")
        paths.extend((work / role / "agent/bundles").rglob("bundle.gz"))
        paths.extend((work / role / "agent/bundles").rglob("metadata.json"))
    paths.extend(path for path in (work / "material").iterdir() if path.is_file())
    paths.append(work / "origin/observations.ndjson")
    paths.append(work / "l2-fixture")
    paths.extend(path for path in (work / "evidence/history-reconstructed-after-gc").rglob("*") if path.is_file())
    return {str(path.relative_to(work)): digest(path) for path in sorted(paths)}


def collect(work):
    value = manifest(work)
    for role, item in value["containers"].items():
        command(["docker", "logs", item["id"]], work / "logs" / (role + ".container.log"))
        if role != "origin":
            command(["docker", "cp", item["id"] + ":/var/log/cdn-go/" + role + "/.", str(work / "logs" / role)],
                    work / "logs" / (role + ".collect.log"))


def stop(work):
    value = manifest(work)
    for role in reversed(ROLES):
        command(["docker", "stop", "-t", "15", value["containers"][role]["id"]], work / "logs" / (role + ".stop.log"))
    collect(work)
    print("GROUP_STOPPED", value["group"], flush=True)


def fix_sockets(work):
    """Advance only the fixture's derived Unix paths, preserving all business checkpoints."""
    if not (work / "SUCCESS").exists():
        raise RuntimeError("socket fix requires the existing passed business group")
    for name in ("final-status", "protected", "reuse-status"):
        old = work / (name + ".json")
        backup = work / "evidence" / (name + "-before-socket-fix.json")
        if not backup.exists() and old.exists():
            backup.write_bytes(old.read_bytes())
            backup.chmod(0o600)
    original = json.loads((work / "evidence/final-status-before-socket-fix.json").read_text())
    expected = json.loads((work / "evidence/protected-before-socket-fix.json").read_text())
    path = work / "evidence/socket-fix-progress.json"
    proof = json.loads(path.read_text()) if path.exists() else {"roles": {}, "reason": "Docker Desktop bind-mounted socket chmod EINVAL; fixture-only native /run paths"}
    value = manifest(work)
    for role in ("l1a", "l1b", "l2a", "l2b"):
        current = api(value, role, "/status")
        assert current["socket_directory"] == "/run/cdn-go-m406/" + role, current
        entry = proof["roles"].setdefault(role, {})
        identity_path = work / role / "agent/state/identity.json"
        identity = json.loads(identity_path.read_text())
        identity.pop("applied_version")
        binding = hashlib.sha256(json.dumps(identity, sort_keys=True).encode()).hexdigest()
        entry.setdefault("identity_binding_sha256", binding)
        assert binding == entry["identity_binding_sha256"], role
        save(path, proof)
        if current["version"] == original[role]["version"]:
            result = api(value, role, "/apply", {"Scenario": original[role]["scenario"]})
            entry["application"] = result
            save(path, proof)
        after = api(value, role, "/status")
        assert after["version"] == original[role]["version"] + 1 and after["attempt"] == original[role]["attempt"] + 1, after
        assert after["installation_id"] == original[role]["installation_id"] and after["scenario"] == original[role]["scenario"], after
        identity = json.loads(identity_path.read_text())
        identity.pop("applied_version")
        assert hashlib.sha256(json.dumps(identity, sort_keys=True).encode()).hexdigest() == entry["identity_binding_sha256"]
        entry["before"], entry["after"], entry["ipc"] = original[role], after, api(value, role, "/ipc")
        save(path, proof)
        print("SOCKET_FIX_NODE_PASS", role, after["version"], flush=True)
    current_hashes = protected(work)
    recovery_root = work / "evidence/history-reconstructed-after-gc"
    recovery_manifest = recovery_root / "manifest.json"
    recovered = {}
    if recovery_manifest.exists():
        receipt = json.loads(recovery_manifest.read_text())
        assert receipt["not_original_physical_retention"] and receipt["not_restored_to_active_store"] and not receipt["business_scenarios_replayed"]
        recovered = {row["OriginalPath"]: row for row in receipt["files"]}
        assert len(recovered) == 8
    for name, sha in expected.items():
        if name == "l2-fixture" or name.endswith("/state/identity.json"):
            continue
        if name not in current_hashes:
            row = recovered[name]
            archived = recovery_root / row["Role"] / str(row["Version"]) / row["Name"]
            assert row["SHA256"] == sha and digest(archived) == sha, (name, "reconstructed history hash mismatch")
            continue
        assert current_hashes[name] == sha, (name, "original material or signed version changed")
    if recovered:
        proof["reconstructed_after_normal_gc"] = str(recovery_manifest)
    collect(work)
    proof["error_logs_after_fix"] = {role: {"bytes": (work / "logs" / role / "error.log").stat().st_size,
                                          "sha256": digest(work / "logs" / role / "error.log")}
                                     for role in ("l1a", "l1b", "l2a", "l2b")}
    proof["business_checkpoints_sha256"] = digest(work / "checkpoints.json")
    save(work / "evidence/socket-fix.json", proof)
    save(work / "final-status.json", {role: api(value, role, "/status") for role in ROLES})
    save(work / "protected.json", protected(work))
    prior_marker = work / "REUSE_SUCCESS"
    if prior_marker.exists():
        archived = work / "evidence/REUSE_SUCCESS-before-socket-fix"
        if not archived.exists():
            prior_marker.rename(archived)
    (work / "SOCKET_FIX_SUCCESS").write_text("Original IDs and signed history preserved; next versions use native private Unix sockets.\n")
    print("SOCKET_FIX_SUCCESS", value["group"], flush=True)


def reuse(work):
    if not (work / "SUCCESS").exists():
        raise RuntimeError("reuse requires an existing successful group")
    expected = json.loads((work / "protected.json").read_text())
    statuses = json.loads((work / "final-status.json").read_text())
    audit_path, before_errors = None, {}
    if (work / "evidence/socket-fix.json").exists():
        collect(work)
        audits = work / "evidence/reuse-error-audits"
        audits.mkdir(mode=0o700, exist_ok=True)
        index = 1
        while (audits / ("ordered-start-%02d.json" % index)).exists():
            index += 1
        audit_path = audits / ("ordered-start-%02d.json" % index)
        before_errors = {role: {"bytes": (work / "logs" / role / "error.log").stat().st_size,
                                "sha256": digest(work / "logs" / role / "error.log")}
                         for role in ("l1a", "l1b", "l2a", "l2b")}
        save(audit_path, {"status": "RUNNING", "before": before_errors, "started_at": time.time(),
                          "scope": "This read-only stop/start attempt; older failures remain in original logs/receipts"})
    start(work)
    value = manifest(work)
    current = {role: api(value, role, "/status") for role in ROLES}
    for role in ("l1a", "l1b", "l2a", "l2b"):
        for field in ("version", "attempt", "scenario", "installation_id"):
            assert statuses[role][field] == current[role][field], (role, field, current[role])
    if (work / "evidence/socket-fix.json").exists():
        ipc = {role: api(value, role, "/ipc") for role in ("l1a", "l1b", "l2a", "l2b")}
        save(work / "reuse-ipc.json", ipc)
    assert expected == protected(work), "retained signed bundles or original identities changed"
    save(work / "reuse-status.json", current)
    stop(work)
    if audit_path:
        after_errors = {}
        for role, entry in before_errors.items():
            path = work / "logs" / role / "error.log"
            after_errors[role] = {"bytes": path.stat().st_size, "sha256": digest(path)}
        clean = before_errors == after_errors
        save(audit_path, {"status": "PASS" if clean else "FAILED", "before": before_errors,
                          "after": after_errors, "zero_new_native_errors": clean, "finished_at": time.time(),
                          "scope": "Original logs preserved; only this correctly ordered read-only attempt is declared clean"})
        assert clean, "new native errors during read-only reuse; failed audit retained"
    (work / "REUSE_SUCCESS").write_text("Original IDs, versions and signed bytes recovered; no scenarios replayed; no new native errors.\n")
    print("REUSE_SUCCESS", value["group"], flush=True)


def main():
    parser = argparse.ArgumentParser()
    sub = parser.add_subparsers(dest="action", required=True)
    builder = sub.add_parser("build")
    builder.add_argument("--out", required=True, type=Path)
    creator = sub.add_parser("create")
    creator.add_argument("--work", required=True, type=Path)
    creator.add_argument("--group", required=True)
    creator.add_argument("--runtime", required=True, type=Path)
    creator.add_argument("--runtime-sha", required=True)
    creator.add_argument("--native", required=True, type=Path)
    creator.add_argument("--linux", required=True, type=Path)
    for name in ("verify", "stop", "reuse", "start", "collect", "fix-sockets"):
        child = sub.add_parser(name)
        child.add_argument("--work", required=True, type=Path)
    args = parser.parse_args()
    if args.action == "build":
        build(args)
    elif args.action == "create":
        create(args)
    else:
        globals()[args.action.replace("-", "_")](args.work.resolve())


if __name__ == "__main__":
    main()
