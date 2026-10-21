#!/usr/bin/env python3
"""M0-11A/17.3: local-only benchmark scaffolding; default is a side-effect-free plan."""
import argparse
import hashlib
import ipaddress
import json
import os
from pathlib import Path, PurePosixPath
import platform
import re
import resource
import shlex
import shutil
import subprocess
import tarfile
import uuid
from urllib.parse import urlsplit

HERE = Path(__file__).resolve().parent
THREADS = 8
CONNECTIONS = 5000
WARMUP_SECONDS = 15
MEASURE_SECONDS = 30
CC_TIMEOUT_SECONDS = 10
WAF_TIMEOUT_SECONDS = 30
WAF_SCENARIOS = {"normal-off": "normal.lua", "normal-on": "normal.lua", "sqli": "sqli.lua", "xss": "xss.lua"}


def safe_path(value):
    if not re.fullmatch(r"/[A-Za-z0-9_./+-]+", value) or ".." in Path(value).parts:
        raise argparse.ArgumentTypeError("Use an absolute path without spaces, '..', quotes or shell metacharacters")
    path = Path(value)
    if path == Path("/"):
        raise argparse.ArgumentTypeError("The filesystem root cannot be a benchmark path")
    return path


def checksum(value):
    if not re.fullmatch(r"[0-9a-f]{64}", value):
        raise argparse.ArgumentTypeError("An explicit lowercase SHA256 is required")
    return value


def address(value):
    try:
        result = ipaddress.IPv4Address(value)
    except ValueError as error:
        raise argparse.ArgumentTypeError("An explicit IPv4 address is required; no DNS lookup") from error
    if result.is_multicast or result.is_unspecified or value == "255.255.255.255":
        raise argparse.ArgumentTypeError("A unicast IPv4 address is required")
    return str(result)


def port(value):
    try:
        number = int(value)
    except ValueError as error:
        raise argparse.ArgumentTypeError("Port must be an integer") from error
    if not 1 <= number <= 65535:
        raise argparse.ArgumentTypeError("Port must be in 1..65535")
    return number


def target(value):
    parsed = urlsplit(value)
    try:
        valid_port = parsed.port is None or 1 <= parsed.port <= 65535
    except ValueError as error:
        raise argparse.ArgumentTypeError("Invalid target port") from error
    if (parsed.scheme != "http" or parsed.username or parsed.password or parsed.query or parsed.fragment
            or parsed.path not in ("/", "/waf-perf") or not valid_port):
        raise argparse.ArgumentTypeError("Target must be http://IPv4[:port]/ or /waf-perf without credentials/query")
    address(parsed.hostname or "")
    return value


def interface(value):
    if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_.:-]{0,31}", value):
        raise argparse.ArgumentTypeError("Invalid network interface name")
    return value


def cc_workers(value):
    if not value.isdecimal() or not 1 <= int(value) <= 16:
        raise argparse.ArgumentTypeError("Explicit CC worker count must be in 1..16")
    return int(value)


def cc_cpus(value):
    if not re.fullmatch(r"\d+(?:,\d+)*", value):
        raise argparse.ArgumentTypeError("Explicit CC CPUs must be comma-separated numbers, without ranges/spaces")
    cpus = [int(number) for number in value.split(",")]
    if len(cpus) != len(set(cpus)) or any(number > 15 for number in cpus):
        raise argparse.ArgumentTypeError("CC CPU numbers must be unique and within 0..15")
    return cpus


def sha256(path):
    digest = hashlib.sha256()
    with path.open("rb") as source:
        for chunk in iter(lambda: source.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def verify_file(path, expected):
    if not path.is_file() or sha256(path) != expected:
        raise RuntimeError("Missing file or SHA256 mismatch: " + str(path))


def native_machine():
    if platform.system() != "Linux" or platform.machine() not in ("x86_64", "amd64"):
        raise RuntimeError("Execution requires a native Linux x86_64 benchmark host; emulation is not a baseline")


def new_output(path, *, mode=0o700):
    # Never overwrite a previous run, source tree, machine configuration or report.
    path.mkdir(parents=True, exist_ok=False, mode=mode)
    path.chmod(mode)


def record_command(command, output, label, *, env=None, timeout=90, expected_exit=0):
    raw = shlex.join([str(part) for part in command])
    with (output / "commands.txt").open("a") as file:
        file.write(raw + "\n")
    result = subprocess.run([str(part) for part in command], capture_output=True, text=True,
                            env=env, timeout=timeout, check=False)
    (output / (label + ".txt")).write_text(result.stdout + result.stderr)
    with (output / "commands.txt").open("a") as file:
        file.write(f"# exit={result.returncode}; output={label}.txt\n")
    if result.returncode != expected_exit:
        raise RuntimeError(f"Command failed ({result.returncode}); inspect {output / (label + '.txt')}")
    return result.stdout + result.stderr


def verify_wrk(args):
    verify_file(args.wrk, args.wrk_sha256)
    # wrk 4.1.0 prints its version then exits 1 because there is no target URL.
    # Never add a target to this probe: that would start a load test.
    output = record_command([args.wrk, "--version"], args.output, "wrk-version", expected_exit=1)
    version = json.loads((HERE / "versions.lock").read_text())["wrk"]["version"]
    if not re.match(r"wrk\s+" + re.escape(version) + r"(?:\s|$)", output):
        raise RuntimeError("wrk version disagrees with versions.lock")


def extract_runtime(archive, output):
    # Inspect all names before extraction; never extract devices, external links or owners.
    with tarfile.open(archive, "r:gz") as bundle:
        members = bundle.getmembers()
        for member in members:
            path = PurePosixPath(member.name)
            if path.is_absolute() or ".." in path.parts or not path.parts or path.parts[0] != "cdn-openresty":
                raise RuntimeError("Unsafe runtime archive path")
            if not (member.isdir() or member.isfile() or member.issym()):
                raise RuntimeError("Unsupported runtime archive entry")
            if member.issym():
                destination = output / member.name
                link = PurePosixPath(member.linkname)
                if link.is_absolute() or not (destination.parent / member.linkname).resolve().is_relative_to(output.resolve()):
                    raise RuntimeError("Runtime archive link escapes its output directory")
        # Extract links last, so no earlier link can redirect a file write.
        for member in members:
            destination = output / member.name
            if member.isdir():
                destination.mkdir(parents=True, exist_ok=True)
            elif member.isfile():
                destination.parent.mkdir(parents=True, exist_ok=True)
                with bundle.extractfile(member) as source, destination.open("xb") as target_file:
                    shutil.copyfileobj(source, target_file)
                destination.chmod(0o755 if member.mode & 0o111 else 0o644)
        for member in members:
            if member.issym():
                destination = output / member.name
                destination.parent.mkdir(parents=True, exist_ok=True)
                destination.symlink_to(member.linkname)
    for directory in (output / "cdn-openresty").rglob("*"):
        if directory.is_dir() and not directory.is_symlink():
            directory.chmod(0o755)
    (output / "cdn-openresty").chmod(0o755)
    return output / "cdn-openresty"


def render(name, replacements, output, *, pending=False):
    text = (HERE / "conf" / (name + ".conf.in")).read_text()
    for key, value in replacements.items():
        text = text.replace("@" + key + "@", str(value))
    if not pending and re.search(r"@[A-Z_]+@", text):
        raise RuntimeError("Unresolved configuration parameter: " + name)
    path = output / (name + (".conf.pending" if pending else ".conf"))
    path.write_text(text)
    path.chmod(0o644)
    return path


def prepare(args, parser):
    if args.role == "load":
        if not args.wrk or not args.wrk_sha256:
            parser.error("load requires --wrk and --wrk-sha256")
    else:
        if not all((args.runtime_archive, args.runtime_sha256, args.listen_ip, args.listen_port)):
            parser.error("edge/origin require --runtime-archive, --runtime-sha256, --listen-ip and --listen-port")
        if args.role == "edge" and not all((args.no_lua_bin, args.no_lua_sha256)):
            parser.error("edge requires --no-lua-bin and --no-lua-sha256")
        if args.role == "edge" and (not args.cc_workers or not args.cc_cpus or len(args.cc_cpus) != args.cc_workers):
            parser.error("edge requires approved --cc-workers and matching --cc-cpus for both baselines")
        if args.role == "origin" and not args.counter_client_ip:
            parser.error("origin requires --counter-client-ip for its private counter endpoint")
        if bool(args.origin_ip) != bool(args.origin_port):
            parser.error("--origin-ip and --origin-port must be supplied together")
    print("Local preparation plan:", args.role, "fresh output", args.output)
    print("Verify supplied SHA256 and versions; render isolated configurations. No sysctl changes and no server startup.")
    if args.role == "load":
        print("Verify SHA256", args.wrk_sha256, args.wrk)
        print(shlex.join([str(args.wrk), "--version"]))
    else:
        print("Verify SHA256", args.runtime_sha256, args.runtime_archive)
        print("Safely unpack cdn-openresty into", args.output)
        binaries = [(args.output / "cdn-openresty/nginx/sbin/nginx", "origin")]
        if args.role == "edge":
            print("Verify SHA256", args.no_lua_sha256, args.no_lua_bin)
            print("CC parameters (not prescribed by the public CC method):", args.cc_workers, args.cc_cpus)
            binaries = [(args.output / "nginx-no-lua", "baseline-no-lua"),
                        (args.output / "cdn-openresty/nginx/sbin/nginx", "baseline-js")]
        for binary, name in binaries:
            print(shlex.join([str(binary), "-V"]))
            print(shlex.join([str(binary), "-p", str(args.output) + "/", "-c", str(args.output / (name + ".conf")), "-t"]))
    if not args.execute:
        print("PLAN ONLY. M0-11B requires separate owner approval before --execute.")
        return
    native_machine()
    # These configurations contain no credentials and workers need directory traversal.
    # The owner must also make pre-existing parent directories traversable by that worker.
    new_output(args.output, mode=0o755)
    if args.role != "load":
        # NGINX opens its prefix error log before reading the explicit error_log directive.
        (args.output / "logs").mkdir(mode=0o755)
    if args.role == "load":
        verify_wrk(args)
        manifest = {"role": args.role, "wrk": str(args.wrk), "wrk_sha256": args.wrk_sha256}
    else:
        verify_file(args.runtime_archive, args.runtime_sha256)
        runtime = extract_runtime(args.runtime_archive, args.output)
        nginx = runtime / "nginx/sbin/nginx"
        version = record_command([nginx, "-V"], args.output, "runtime-version")
        lock = json.loads((HERE.parent / "deps.lock.json").read_text())
        expected = next(item["version"] for item in lock["sources"] if item["name"] == "openresty")
        if "openresty/" + expected not in version:
            raise RuntimeError("Runtime does not match the fixed OpenResty version")
        replacements = {"OUTPUT": args.output, "RUNTIME": runtime, "LISTEN_IP": args.listen_ip,
                        "LISTEN_PORT": args.listen_port, "COUNTER_CLIENT_IP": args.counter_client_ip or ""}
        if args.role == "edge":
            replacements.update(CC_WORKERS=args.cc_workers,
                                CC_AFFINITY=" ".join(format(1 << cpu, "016b") for cpu in args.cc_cpus))
        if args.origin_ip:
            replacements.update(ORIGIN_IP=args.origin_ip, ORIGIN_PORT=args.origin_port)
        configs = []
        if args.role == "edge":
            verify_file(args.no_lua_bin, args.no_lua_sha256)
            no_lua = args.output / "nginx-no-lua"
            shutil.copyfile(args.no_lua_bin, no_lua)
            no_lua.chmod(0o755)
            flags = record_command([no_lua, "-V"], args.output, "no-lua-version")
            if "openresty/" + expected not in flags:
                raise RuntimeError("The no-Lua binary has a different OpenResty version")
            symbols = record_command(["nm", str(no_lua)], args.output, "no-lua-symbols")
            dynamic = record_command(["readelf", "-d", str(no_lua)], args.output, "no-lua-dynamic")
            if re.search(r"(?:lua-nginx-module|stream-lua-nginx-module|lua-upstream|ngx_lua|ngx_stream_lua|luajit)", flags + dynamic, re.I):
                raise RuntimeError("The no-Lua baseline still contains a Lua module/library")
            if re.search(r"\b(?:lua_|luaL_|luaJIT_|ngx_http_lua_|ngx_stream_lua_)", symbols):
                raise RuntimeError("The no-Lua baseline contains Lua symbols")
            shutil.copyfile(HERE / "js-challenge.lua", args.output / "js-challenge.lua")
            (args.output / "js-challenge.lua").chmod(0o644)
            configs.append((no_lua, render("baseline-no-lua", replacements, args.output)))
            configs.append((nginx, render("baseline-js", replacements, args.output)))
            render("waf", replacements, args.output, pending=True)
            print("waf.conf.pending is inactive: real ten-module M7 integration is absent.")
        else:
            configs.append((nginx, render("origin", replacements, args.output)))
        commands = []
        for number, (binary, config) in enumerate(configs):
            command = [binary, "-p", str(args.output) + "/", "-c", config]
            record_command([*command, "-t"], args.output, "nginx-config-" + str(number))
            commands.append({"start": [str(part) for part in command],
                             "stop": [str(part) for part in [*command, "-s", "quit"]]})
        manifest = {"role": args.role, "runtime_sha256": args.runtime_sha256,
                    "no_lua_sha256": args.no_lua_sha256, "manual_server_commands": commands}
        if args.role == "edge":
            manifest["cc_parameters"] = {"workers": args.cc_workers, "cpus": args.cc_cpus,
                                         "same_configuration_required_for_both_baselines": True}
    manifest["configuration_sha256"] = {
        path.name: sha256(path) for path in sorted(args.output.iterdir())
        if path.is_file() and (".conf" in path.name or path.suffix == ".lua")}
    manifest["bench_source_sha256"] = {
        str(path.relative_to(HERE)): sha256(path) for path in sorted(HERE.rglob("*"))
        if path.is_file() and (path.suffix in (".py", ".sh", ".lua", ".in") or path.name == "versions.lock")}
    (args.output / "preparation.json").write_text(json.dumps(manifest, indent=2) + "\n")
    print("Prepared only; no server was started. Record hardware and receive approval before testing.")


def collect_host(args):
    commands = [["uname", "-a"], ["cat", "/etc/os-release"], ["lscpu"], ["free", "-b"],
                ["ip", "-details", "link", "show", "dev", args.interface],
                ["ip", "-s", "addr", "show", "dev", args.interface], ["ip", "route", "show"],
                ["ethtool", args.interface], ["cat", "/proc/net/netstat"], ["cat", "/proc/net/snmp"],
                ["cat", "/proc/interrupts"], ["df", "-h"], ["timedatectl", "show"],
                ["sysctl", "net.core.somaxconn", "net.ipv4.tcp_max_syn_backlog", "net.ipv4.ip_local_port_range",
                 "net.ipv4.tcp_tw_reuse", "net.core.netdev_max_backlog"]]
    for command in commands:
        print(shlex.join(command))
    if not args.execute:
        print("PLAN ONLY: no host collection performed. --execute is for the separately approved benchmark machines.")
        return
    native_machine()
    new_output(args.output)
    failures = []
    for number, command in enumerate(commands):
        try:
            record_command(command, args.output, f"host-{number:02d}")
        except (OSError, RuntimeError, subprocess.TimeoutExpired) as error:
            failures.append(str(error))
    result = {"role": args.role, "interface": args.interface, "rlimit_nofile": resource.getrlimit(resource.RLIMIT_NOFILE),
              "cpu_count": os.cpu_count(), "failures": failures}
    (args.output / "host.json").write_text(json.dumps(result, indent=2) + "\n")
    if failures:
        raise RuntimeError("Host collection incomplete; see host.json. No system settings were modified.")


def wrk_commands(args):
    run_id = f"{uuid.uuid4().int:039d}"
    result = []
    waf = args.action == "run-waf"
    for phase, duration in (("warmup", WARMUP_SECONDS), ("measure", MEASURE_SECONDS)):
        command = [str(args.wrk), f"-t{THREADS}", f"-c{CONNECTIONS}", f"-d{duration}s", "--timeout",
                   f"{WAF_TIMEOUT_SECONDS if waf else CC_TIMEOUT_SECONDS}s"]
        if waf:
            command += ["--latency", "-s", str(HERE / WAF_SCENARIOS[args.scenario])]
        elif getattr(args, "aux_latency", False):
            # Separate diagnostic run; never alter the formal acceptance command.
            command += ["-s", str(HERE / "latency.lua")]
        command.append(args.target)
        if waf:
            command += ["--", run_id + ("01" if phase == "warmup" else "02")]
        result.append((phase, command))
    return run_id, result


def run_benchmark(args, parser):
    expected_path = "/waf-perf" if args.action == "run-waf" else "/"
    if urlsplit(args.target).path != expected_path:
        parser.error("Target path must be " + expected_path)
    if args.action == "run-baseline" and (not args.cc_workers or not args.cc_cpus or len(args.cc_cpus) != args.cc_workers):
        parser.error("baseline requires the same approved --cc-workers and --cc-cpus recorded by edge preparation")
    run_id, commands = wrk_commands(args)
    print("Scenario:", args.scenario, "run ID:", run_id, "fresh output:", args.output)
    for phase, command in commands:
        print(phase + ": " + shlex.join(command))
    if not args.execute:
        print("PLAN ONLY. No target contacted; baseline results remain pending owner approval.")
        return
    if args.action == "run-waf":
        raise RuntimeError("M7 ten-module protection pipeline is absent; ALL WAF execution is refused. FFI is not a substitute.")
    native_machine()
    if (os.cpu_count() or 0) < 16 or resource.getrlimit(resource.RLIMIT_NOFILE)[0] < 10000:
        raise RuntimeError("Need at least 16 logical CPUs and an existing NOFILE limit >=10000; no limits are changed automatically")
    new_output(args.output)
    verify_wrk(args)
    results = {"scenario": args.scenario, "run_id": run_id, "target": args.target,
               "wrk_sha256": args.wrk_sha256, "phases": [],
               "auxiliary_latency": getattr(args, "aux_latency", False),
               "declared_edge_cc_parameters": {"workers": args.cc_workers, "cpus": args.cc_cpus},
               "acceptance": "Raw measurements only; compare hardware, node counters and §17.3 in the signed-off report"}
    for phase, command in commands:
        output = record_command(command, args.output, phase, timeout=MEASURE_SECONDS + 60)
        rps = re.search(r"^Requests/sec:\s+([\d.]+)\s*$", output, re.M)
        if not rps:
            raise RuntimeError("wrk output has no request rate; incomplete run")
        socket_errors = re.search(r"Socket errors:\s+connect (\d+), read (\d+), write (\d+), timeout (\d+)", output)
        wrong_status = re.search(r"Non-2xx or 3xx responses:\s+(\d+)", output)
        phase_result = {"phase": phase, "requests_per_second": float(rps[1]),
                        "socket_errors": list(map(int, socket_errors.groups())) if socket_errors else [0, 0, 0, 0],
                        "non_success_statuses": int(wrong_status[1]) if wrong_status else 0}
        if getattr(args, "aux_latency", False):
            latency = re.search(r"^BENCH_LATENCY (\{[^\n]+\})$", output, re.M)
            if not latency:
                raise RuntimeError("Auxiliary latency callback has no result; do not infer percentiles")
            phase_result["latency"] = json.loads(latency[1])
        results["phases"].append(phase_result)
        (args.output / "result.json").write_text(json.dumps(results, indent=2) + "\n")
        if any(phase_result["socket_errors"]) or phase_result["non_success_statuses"]:
            raise RuntimeError("wrk reported socket/timeouts or non-success responses; this run cannot pass")
    print("Warmup and formal outputs saved separately. No performance acceptance is inferred automatically.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="action", required=True)
    for action in ("prepare", "collect-host", "run-baseline", "run-waf"):
        command = commands.add_parser(action)
        command.add_argument("--execute", action="store_true", help="only after separate M0-11B owner approval")
        command.add_argument("--output", type=safe_path, required=True, help="new isolated output directory")
        if action == "prepare":
            command.add_argument("--role", choices=("load", "edge", "origin"), required=True)
            for name in ("wrk", "runtime-archive", "no-lua-bin"):
                command.add_argument("--" + name, type=safe_path)
            for name in ("wrk-sha256", "runtime-sha256", "no-lua-sha256"):
                command.add_argument("--" + name, type=checksum)
            for name in ("listen-ip", "origin-ip", "counter-client-ip"):
                command.add_argument("--" + name, type=address)
            for name in ("listen-port", "origin-port"):
                command.add_argument("--" + name, type=port)
            command.add_argument("--cc-workers", type=cc_workers)
            command.add_argument("--cc-cpus", type=cc_cpus)
        elif action == "collect-host":
            command.add_argument("--interface", type=interface, required=True)
            command.add_argument("--role", choices=("load", "edge", "origin"), required=True)
        else:
            command.add_argument("--scenario", choices=tuple(WAF_SCENARIOS) if action == "run-waf" else ("no-lua", "js"), required=True)
            command.add_argument("--target", type=target, required=True)
            command.add_argument("--wrk", type=safe_path, required=True)
            command.add_argument("--wrk-sha256", type=checksum, required=True)
            if action == "run-baseline":
                command.add_argument("--cc-workers", type=cc_workers, required=True)
                command.add_argument("--cc-cpus", type=cc_cpus, required=True)
                command.add_argument("--aux-latency", action="store_true",
                                     help="separate diagnostic run with done-only percentile reporting; not formal acceptance")
    args = parser.parse_args()
    if args.action == "prepare":
        prepare(args, parser)
    elif args.action == "collect-host":
        collect_host(args)
    else:
        run_benchmark(args, parser)


if __name__ == "__main__":
    main()
