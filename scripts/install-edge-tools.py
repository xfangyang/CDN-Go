#!/usr/bin/env python3
"""Build isolated native Lua test tools; never build NGINX in the daily gate."""
import hashlib
import json
import os
from pathlib import Path
import platform
import shutil
import subprocess
import sys

REPO = Path(__file__).resolve().parents[1]
EDGE = REPO / "edge"
sys.path.insert(0, str(EDGE / "build"))
from fetch import fetch


def run(command, cwd, env):
    subprocess.run([str(value) for value in command], cwd=str(cwd), env=env, check=True)


def main():
    work = EDGE / ".work"
    prefix = work / "tools"
    lock_path = EDGE / "test/rocks.lock"
    deps_path = EDGE / "deps.lock.json"
    digest = hashlib.sha256(lock_path.read_bytes() + deps_path.read_bytes()
                            + Path(__file__).read_bytes() + platform.platform().encode()).hexdigest()
    marker = prefix / "input.sha256"
    if marker.exists() and marker.read_text().strip() == digest:
        for tool, version in (("busted", "2.2.0"), ("luacheck", "1.2.0"), ("luarocks", "3.12.2")):
            result = subprocess.check_output([str(prefix / "bin" / tool), "--version"], text=True)
            if version not in result:
                raise RuntimeError("Installed tool version mismatch: " + tool)
        print("Lua test tools already installed at locked versions; no downloads.")
        return
    lock = json.loads(lock_path.read_text())
    deps = json.loads(deps_path.read_text())
    cache = work / "sources"
    cache.mkdir(parents=True, exist_ok=True)
    openresty = next(item for item in deps["sources"] if item["file"].startswith("openresty-"))
    archive = fetch(openresty, cache)
    rocks_archive = fetch(lock["luarocks"], cache)
    source = work / "native-source"
    # This directory contains only sources produced by this installer.
    if source.exists():
        shutil.rmtree(source)
    source.mkdir()
    env = os.environ.copy()
    if platform.system() == "Darwin":
        env["MACOSX_DEPLOYMENT_TARGET"] = "11.0"
    run(["tar", "-xzf", archive, "-C", source,
         "openresty-1.31.1.1/bundle/LuaJIT-" + deps["luajit"]], REPO, env)
    lua = source / ("openresty-1.31.1.1/bundle/LuaJIT-" + deps["luajit"])
    run(["make", "-j2", "BUILDMODE=static", "XCFLAGS=-DLUAJIT_ENABLE_LUA52COMPAT"], lua, env)
    run(["make", "install", "BUILDMODE=static", "PREFIX=" + str(prefix)], lua, env)
    run(["tar", "-xzf", rocks_archive, "-C", source], REPO, env)
    rocks_source = source / ("luarocks-" + lock["luarocks"]["version"])
    run(["./configure", "--prefix=" + str(prefix), "--with-lua=" + str(prefix),
         "--with-lua-include=" + str(prefix / "include/luajit-2.1"), "--with-lua-interpreter=luajit"], rocks_source, env)
    run(["make"], rocks_source, env)
    run(["make", "install"], rocks_source, env)
    rocks_cache = work / "rocks"
    rocks_cache.mkdir(exist_ok=True)
    config = work / "luarocks-config.lua"
    config.write_text('rocks_servers = {}\nlocal_cache = [[' + str(work / "rockcache") + ']]\n')
    env["LUAROCKS_CONFIG"] = str(config)
    for item in lock["rocks"]:
        package = fetch(item, rocks_cache)
        command = [prefix / "bin/luarocks", "--tree=" + str(prefix)]
        cwd = source
        if "source" in item:
            original = fetch(item["source"], rocks_cache)
            run(["tar", "-xzf", original, "-C", source], REPO, env)
            cwd = source / item["source"]["directory"]
            command += ["make", package, "--deps-mode=none"]
        else:
            command += ["install", package, "--deps-mode=none"]
        run(command, cwd, env)
    marker.write_text(digest + "\n")
    print("Locked Lua test tools installed locally:", prefix)


if __name__ == "__main__":
    main()
