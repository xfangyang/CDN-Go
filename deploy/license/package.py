#!/usr/bin/env python3
"""M1-09 offline trial packaging; this does not implement the M9 stable release gate."""
import argparse
import base64
import gzip
import json
import os
import shutil
import sys
import tarfile
import tempfile
from pathlib import Path

import install


def package(options):
    install.need(install.NAME.fullmatch(options.version), 'invalid version')
    install.need(options.system in install.LOCK['systems'], 'unsupported dependency system')
    install.regular(options.binary, install.MAX_ARCHIVE_BYTES)
    install.check_binary(options.binary)
    install.regular(options.signing_key, 4096)
    install.need(options.signing_key.stat().st_mode & 0o777 == 0o600, 'signing key must be 0600')
    install.need(not options.output.exists(), 'existing package output; overwrite refused')
    options.output.parent.mkdir(parents=True, exist_ok=True)
    # Package input must contain only the metadata and native packages: no keys or configs.
    with tempfile.TemporaryDirectory(prefix='cdn-license-package-') as temporary:
        staged = Path(temporary)
        bundle_name = 'license-dependencies-' + options.system.replace(':', '-') + '-amd64.tar.gz'
        archive = staged / bundle_name
        with archive.open('xb') as stream, gzip.GzipFile(filename='', mode='wb', fileobj=stream, mtime=0) as compressed:
            with tarfile.open(fileobj=compressed, mode='w') as tar:
                for path in sorted(options.packages.iterdir()):
                    install.regular(path, install.MAX_ARCHIVE_BYTES)
                    info = tarfile.TarInfo(path.name)
                    info.size, info.mode = path.stat().st_size, 0o600
                    with path.open('rb') as source:
                        tar.addfile(info, source)
        install.extract_dependencies(archive, staged / 'validate', options.system)
        manifest = {'schema': 'v1', 'version': options.version, 'channel': 'trial',
                    'published_at': options.published_at, 'minimum_upgrade_version': '0.0.0',
                    'files': [{'name': f.name, 'sha256': install.digest(f), 'size': f.stat().st_size}
                              for f in (options.binary, archive)]}
        manifest['files'][0]['name'] = 'cdn-license'
        raw = json.dumps(manifest, sort_keys=True, separators=(',', ':')).encode()
        install.private_write(staged / 'message', b'cdn-go-release-manifest-v1\n' + raw)
        signature = install.command(['openssl', 'pkeyutl', '-sign', '-inkey', options.signing_key,
                                     '-rawin', '-in', staged / 'message'])
        install.need(len(signature) == 64, 'an Ed25519 release signing key is required')
        install.private_write(staged / 'manifest.json', json.dumps({'manifest': manifest,
                              'signature': base64.urlsafe_b64encode(signature).decode().rstrip('=')}))
        install.private_write(staged / 'release-public.pem', install.command(
            ['openssl', 'pkey', '-in', options.signing_key, '-pubout']))
        shutil.copyfile(options.binary, staged / 'cdn-license')
        with tempfile.TemporaryDirectory(prefix='cdn-license-package-verify-') as check:
            install.verified_inputs(staged, staged / 'manifest.json', staged / 'release-public.pem',
                                    install.digest(staged / 'release-public.pem'), options.version, Path(check))
        options.output.mkdir(mode=0o755)
        for name in ('cdn-license', bundle_name, 'manifest.json', 'release-public.pem'):
            shutil.copyfile(staged / name, options.output / name)
    print('Trial package prepared; no stable publication or real-system validation is claimed.')
    print('Release public PEM SHA-256: ' + install.digest(options.output / 'release-public.pem'))


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--version', required=True)
    parser.add_argument('--system', choices=install.LOCK['systems'], required=True)
    parser.add_argument('--binary', type=Path, required=True)
    parser.add_argument('--packages', type=Path, required=True)
    parser.add_argument('--signing-key', type=Path, required=True)
    parser.add_argument('--published-at', required=True)
    parser.add_argument('--output', type=Path, required=True)
    package(parser.parse_args())


if __name__ == '__main__':
    try:
        main()
    except (ValueError, OSError, KeyError, TypeError, tarfile.TarError) as error:
        sys.exit('License packaging failed: ' + (str(error) if isinstance(error, ValueError) else type(error).__name__))
