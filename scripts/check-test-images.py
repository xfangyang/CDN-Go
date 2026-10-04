#!/usr/bin/env python3
"""Pin the upstream Testcontainers hard-coded Ryuk tag to our verified digest.

M0-12: upstream v0.44.0 does not offer a Ryuk image override. Verify an existing
tag, or fetch only the locked index and tag it locally before tests. A conflicting
tag is an error, never silently replaced. PostgreSQL/Redis fixtures use digests.
"""
import json
import subprocess
import sys
from pathlib import Path


def verify_metadata(metadata, repository, expected):
    if repository + '@' + expected not in metadata.get('RepoDigests', []):
        raise ValueError(f'{repository}: cached image digest mismatch; stopped without replacement')


def main():
    root = Path(__file__).resolve().parents[1]
    images = json.loads((root / 'deploy/dev/images.lock.json').read_text())['images']
    name = 'testcontainers/ryuk'
    lock = images[name]
    reference = name + ':' + lock['tag']
    found = subprocess.run(['docker', 'image', 'inspect', reference], capture_output=True, text=True, check=False)
    if found.returncode:
        subprocess.run(['docker', 'pull', name + '@' + lock['index']], check=True)
        subprocess.run(['docker', 'tag', name + '@' + lock['index'], reference], check=True)
        found = subprocess.run(['docker', 'image', 'inspect', reference], capture_output=True, text=True, check=True)
    verify_metadata(json.loads(found.stdout)[0], name, lock['index'])
    print('Testcontainers Ryuk 0.14.0 image digest: PASS')


if __name__ == '__main__':
    try:
        main()
    except (ValueError, OSError, subprocess.CalledProcessError) as error:
        sys.exit(str(error))
