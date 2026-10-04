#!/usr/bin/env python3
"""M0-11A: parse inputs and check method invariants without running benchmark code."""
import ast
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
REQUIRED_CONSTANTS = {"THREADS": 8, "CONNECTIONS": 5000, "WARMUP_SECONDS": 15,
                      "MEASURE_SECONDS": 30, "CC_TIMEOUT_SECONDS": 10, "WAF_TIMEOUT_SECONDS": 30}
ALLOWED_PLACEHOLDERS = {"OUTPUT", "RUNTIME", "LISTEN_IP", "LISTEN_PORT", "COUNTER_CLIENT_IP",
                        "CC_WORKERS", "CC_AFFINITY", "ORIGIN_IP", "ORIGIN_PORT", "WAF_ACCESS_HANDLER"}


def main():
    trees = {}
    for path in sorted(HERE.glob("*.py")):
        tree = ast.parse(path.read_text(), filename=str(path))
        trees[path.name] = tree
        for node in ast.walk(tree):
            if isinstance(node, ast.Call) and any(keyword.arg == "shell" and
                    isinstance(keyword.value, ast.Constant) and keyword.value.value is True for keyword in node.keywords):
                raise AssertionError("No benchmark helper may execute a shell command string")
    for path in sorted(HERE.glob("*.sh")):
        lines = path.read_text().splitlines()
        for number, line in enumerate(lines):
            marker = re.search(r"\bpython3\b.*<<\s*['\"]?([A-Za-z_][A-Za-z0-9_]*)['\"]?", line)
            if marker:
                end = next((index for index in range(number + 1, len(lines)) if lines[index] == marker[1]), None)
                assert end is not None, "Unterminated Python heredoc: " + str(path)
                ast.parse("\n".join(lines[number + 1:end]), filename=f"{path}:{number + 2}")
    constants = {}
    for node in trees["bench.py"].body:
        if isinstance(node, ast.Assign) and len(node.targets) == 1 and isinstance(node.targets[0], ast.Name):
            if node.targets[0].id in REQUIRED_CONSTANTS:
                constants[node.targets[0].id] = ast.literal_eval(node.value)
    assert constants == REQUIRED_CONSTANTS, "The approved timing/thread/connection parameters changed"
    lock = json.loads((HERE / "versions.lock").read_text())
    assert lock["schema"] == 1 and lock["target"] == "linux/amd64"
    assert lock["wrk"]["version"] == "4.1.0"
    for entry in [lock["wrk"], *lock["wrk"]["dependencies"]]:
        assert re.fullmatch(r"[0-9a-f]{64}", entry["sha256"]), "Missing fixed source checksum"
    assert re.fullmatch(r"[0-9a-f]{40}", lock["wrk"]["commit"])
    assert (HERE / lock["runtime_lock"]).is_file() and (HERE / lock["builder_lock"]).is_file()
    templates = {path.stem.replace(".conf", ""): path.read_text() for path in (HERE / "conf").glob("*.conf.in")}
    assert set(templates) == {"baseline-no-lua", "baseline-js", "origin", "waf"}
    inline_lua = []
    for name, text in templates.items():
        placeholders = set(re.findall(r"@([A-Z_]+)@", text))
        assert placeholders <= ALLOWED_PLACEHOLDERS, name + " has unknown parameters"
        assert {"OUTPUT", "LISTEN_IP", "LISTEN_PORT"} <= placeholders
        # Static brace/quote check only; nginx -t belongs to future approved preparation.
        code = re.sub(r"(?m)^\s*#.*$", "", text)
        quoted = re.compile(r'''"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*' ''', re.X | re.S)
        structural = quoted.sub("", code)
        assert '"' not in structural and "'" not in structural, name + " has unclosed quote"
        depth = 0
        for char in structural:
            if char == "{":
                depth += 1
            elif char == "}":
                depth -= 1
            assert depth >= 0, name + " has unmatched closing brace"
        assert depth == 0, name + " has unmatched opening brace"
        for required in ("access_log off;", "gzip off;", "keepalive_requests 10000;", "keepalive_timeout 30s;"):
            assert required in text, name + " omitted approved configuration: " + required
        if name.startswith("baseline-"):
            assert {"CC_WORKERS", "CC_AFFINITY"} <= placeholders
            assert "worker_processes @CC_WORKERS@;" in text
        if name == "baseline-no-lua":
            assert not re.search(r"(?m)^\s*(?:\w+_by_lua\w*|lua_\w+|load_module)\b", text)
        if name == "waf":
            assert "worker_processes 12;" in text and "proxy_cache off;" in text
            affinity = re.search(r"worker_cpu_affinity\s+([^;]+);", text)[1].split()
            assert affinity == [format(1 << cpu, "016b") for cpu in range(4, 16)]
            assert {"ORIGIN_IP", "ORIGIN_PORT", "WAF_ACCESS_HANDLER"} <= placeholders
        for number, match in enumerate(re.finditer(r"content_by_lua_block\s*\{\n(.*?)^            \}", text, re.S | re.M)):
            inline_lua.append((name + "-" + str(number) + ".lua", match[1]))
    assert len(inline_lua) == 2, "Origin hit-counter Lua blocks must also be parsed"
    luajit = Path(os.environ.get("CDN_BENCH_LUAJIT", HERE.parent / ".work/tools/bin/luajit")).resolve()
    if not luajit.is_file():
        raise SystemExit("M0-09 fixed LuaJIT is required; Lua parsing cannot be skipped")
    with tempfile.TemporaryDirectory(prefix="cdn-go-bench-syntax-") as directory:
        for name, source in inline_lua:
            path = Path(directory) / name
            path.write_text(source)
            env = os.environ.copy()
            env["CDN_BENCH_LUA_SOURCE"] = str(path)
            subprocess.run([str(luajit), "-e", 'assert(loadfile(os.getenv("CDN_BENCH_LUA_SOURCE")))'],
                           env=env, check=True)
    print("M0-11A: Python AST, embedded Python/Lua, fixed parameters and four templates checked; no benchmark executed.")


if __name__ == "__main__":
    main()
