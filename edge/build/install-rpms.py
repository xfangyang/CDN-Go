#!/usr/bin/env python3
"""M0-09: install an exact, checked RPM set without consulting a live repository."""
import hashlib
import json
from pathlib import Path
import subprocess

lock = json.loads(Path("/rpm-lock/rpms.lock.json").read_text())
packages = []
for item in lock["packages"]:
    path = Path("/rpms") / item["file"]
    if hashlib.sha256(path.read_bytes()).hexdigest() != item["sha256"]:
        raise RuntimeError("RPM SHA256 mismatch (stopped): " + item["file"])
    packages.append(str(path))
subprocess.run(["rpm", "--import", "/etc/pki/rpm-gpg/RPM-GPG-KEY-AlmaLinux"], check=True)
subprocess.run(["rpmkeys", "--checksig"] + packages, check=True)
subprocess.run(["dnf", "-y", "--disablerepo=*", "--setopt=install_weak_deps=False",
                "--setopt=localpkg_gpgcheck=True", "install"] + packages, check=True)
