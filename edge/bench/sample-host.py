#!/usr/bin/env python3
"""M0-11B: bounded, read-only /proc sampling on an approved benchmark host."""
import argparse
import json
import os
from pathlib import Path
import platform
import re
import time


def named_counters(text):
    lines = text.splitlines()
    if len(lines) % 2:
        raise ValueError("Incomplete kernel counter pair")
    result = {}
    for header, values in zip(lines[::2], lines[1::2]):
        names, numbers = header.split(), values.split()
        if names[0] != numbers[0] or len(names) != len(numbers):
            raise ValueError("Kernel counter header/value mismatch")
        result[names[0].rstrip(":")] = dict(zip(names[1:], map(int, numbers[1:])))
    return result


def network_counters(text, interface):
    for line in text.splitlines()[2:]:
        name, values = line.split(":", 1)
        if name.strip() == interface:
            values = list(map(int, values.split()))
            if len(values) != 16:
                raise ValueError("Unexpected network counter layout")
            names = ("rx_bytes", "rx_packets", "rx_errors", "rx_drops",
                     "tx_bytes", "tx_packets", "tx_errors", "tx_drops")
            return dict(zip(names, values[:4] + values[8:12]))
    raise ValueError("Interface missing from /proc/net/dev")


def snapshot(interface):
    cpu = {}
    for line in Path("/proc/stat").read_text().splitlines():
        if line.startswith("cpu"):
            name, *values = line.split()
            # guest/guest_nice are already included in user/nice; do not count twice.
            cpu[name] = list(map(int, values[:8]))
    memory = {}
    for line in Path("/proc/meminfo").read_text().splitlines():
        name, value = line.split(":", 1)
        if name in ("MemTotal", "MemAvailable", "SwapTotal", "SwapFree"):
            memory[name + "_kib"] = int(value.split()[0])
    processes = []
    for directory in Path("/proc").iterdir():
        if not directory.name.isdecimal():
            continue
        try:
            comm = (directory / "comm").read_text().strip()
            if comm not in ("nginx", "nginx-no-lua", "wrk"):
                continue
            raw = (directory / "stat").read_text().rsplit(") ", 1)[1].split()
            status = (directory / "status").read_text()
            allowed = re.search(r"^Cpus_allowed_list:\s*(.+)$", status, re.M)
            processes.append({"pid": int(directory.name), "comm": comm,
                              "ppid": int(raw[1]), "cpu_ticks": int(raw[11]) + int(raw[12]),
                              "rss_pages": int(raw[21]), "cpus_allowed": allowed[1] if allowed else None})
        except (FileNotFoundError, ProcessLookupError):
            continue
    tcp = named_counters(Path("/proc/net/netstat").read_text())["TcpExt"]
    ip = named_counters(Path("/proc/net/snmp").read_text())
    return {"time_ns": time.time_ns(), "monotonic_ns": time.monotonic_ns(),
            "cpu": cpu, "memory": memory, "load_average": list(os.getloadavg()),
            "network": network_counters(Path("/proc/net/dev").read_text(), interface),
            "tcp_ext": tcp, "tcp": ip["Tcp"], "processes": processes}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--interface", required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--seconds", type=int, default=120)
    parser.add_argument("--execute", action="store_true")
    args = parser.parse_args()
    if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_.:-]{0,31}", args.interface):
        parser.error("Invalid interface")
    if not args.output.is_absolute() or ".." in args.output.parts or args.output == Path("/"):
        parser.error("Output must be a fresh absolute directory")
    if not 1 <= args.seconds <= 600:
        parser.error("Duration must be within 1..600 seconds")
    if not args.execute:
        print("PLAN ONLY: sample /proc once per second; no network requests or system setting changes")
        return
    if platform.system() != "Linux" or platform.machine() != "x86_64":
        parser.error("Native Linux x86_64 benchmark host required")
    args.output.mkdir(parents=True, exist_ok=False, mode=0o700)
    args.output.chmod(0o700)
    start = time.monotonic()
    metadata = {"pid": os.getpid(), "interface": args.interface, "interval_seconds": 1,
                "max_seconds": args.seconds, "clock_ticks": os.sysconf("SC_CLK_TCK"),
                "page_bytes": os.sysconf("SC_PAGE_SIZE"), "stop_file": str(args.output / "STOP")}
    (args.output / "metadata.json").write_text(json.dumps(metadata, indent=2) + "\n")
    with (args.output / "samples.jsonl").open("x") as target:
        while True:
            target.write(json.dumps(snapshot(args.interface), separators=(",", ":")) + "\n")
            target.flush()
            elapsed = time.monotonic() - start
            if (args.output / "STOP").exists() or elapsed >= args.seconds:
                break
            time.sleep(min(1, args.seconds - elapsed))


if __name__ == "__main__":
    main()
