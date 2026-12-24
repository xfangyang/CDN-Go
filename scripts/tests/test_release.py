"""M9-05 / §15.7: release scan and third party license list."""
import contextlib
import importlib.util
import io
import struct
import subprocess
import tarfile
import tempfile
import unittest
from pathlib import Path

SCRIPTS = Path(__file__).resolve().parents[1]


def load(name):
    spec = importlib.util.spec_from_file_location(name.replace('-', '_'), SCRIPTS / (name + '.py'))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


scan = load('release-scan')
licenses = load('release-licenses')


def program(tags=b'production', extra_section=None):
    """A minimal ELF64 file with named sections and Go build information."""
    body = b'build\t-tags=' + tags + b'\n'
    names = [b'', b'.shstrtab'] + ([extra_section] if extra_section else [])
    table = b''
    offsets = []
    for name in names:
        offsets.append(len(table))
        table += name + b'\0'
    header_size, width = 64, 64
    names_offset = header_size + len(body)
    sections_offset = names_offset + len(table)
    header = bytearray(header_size)
    header[:6] = b'\x7fELF\x02\x01'
    struct.pack_into('<Q', header, 40, sections_offset)
    struct.pack_into('<HHH', header, 58, width, len(names), 1)
    entries = bytearray()
    for index, offset in enumerate(offsets):
        entry = bytearray(width)
        struct.pack_into('<I', entry, 0, offset)
        if index == 1:
            struct.pack_into('<Q', entry, 24, names_offset)
        entries += entry
    return bytes(header) + body + table + bytes(entries)


def tarball(files):
    out = io.BytesIO()
    with tarfile.open(fileobj=out, mode='w:gz') as bundle:
        for name, content in files.items():
            info = tarfile.TarInfo(name)
            info.size = len(content)
            bundle.addfile(info, io.BytesIO(content))
    return out.getvalue()


def private_key():
    with tempfile.TemporaryDirectory() as temporary:
        path = Path(temporary) / 'k'
        subprocess.run(['openssl', 'genpkey', '-algorithm', 'Ed25519', '-out', path], check=True,
                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        return path.read_bytes()


class ScanTest(unittest.TestCase):
    def scan(self, files, script=b'#!/bin/bash\n'):
        with tempfile.TemporaryDirectory() as temporary:
            directory = Path(temporary)
            (directory / 'manifest.json').write_text('{}')
            (directory / 'install-master.sh').write_bytes(script)
            (directory / 'cdn-master-1.0.0-linux-amd64.tar.gz').write_bytes(tarball(files))
            return scan.scan(directory)

    def clean(self, **extra):
        return {'bin/cdn-master': program(), 'share/install.py': b'# installer\n',
                'node/1.0.0/openresty.tar.gz': tarball({'lib/x.lua': b'-- TEST ONLY in a third party file'}), **extra}

    def test_M905_clean_release_passes(self):
        header_only = b'return "-----BEGIN PRIVATE KEY-----" .. body'
        self.assertEqual(self.scan(self.clean(**{'share/code.py': header_only})), [])

    def test_M905_secrets_and_test_material_are_refused(self):
        key = private_key()
        cases = {
            '含私钥': {'share/a.pem': key},
            '环境变量文件': {'share/master.env': b'A=1'},
            '密钥或秘密文件名': {'share/secrets.json': b'{}'},
            '含测试标记 TEST ONLY': {'share/b.yaml': b'password: TEST ONLY'},
            '含测试标记 TEST-ONLY': {'bin/cdn-master': program() + b'TEST-ONLY-token'},
            '调试符号': {'bin/cdn-master': program(extra_section=b'.debug_info')},
            '构建标签': {'bin/cdn-master': program(tags=b'integration')},
            '不是可识别的 Linux 程序': {'node/1.0.0/cdn-agent-linux-amd64': b'#!/bin/sh'},
        }
        for expected, files in cases.items():
            with self.subTest(expected):
                found = self.scan(self.clean(**files))
                self.assertTrue(any(expected in item for item in found), found)

    def test_M905_entries_the_installer_refuses(self):
        for entry in ('share/a@.service', 'share/.hidden', 'a/b/c/d/e/f/g', 'share/sp ace'):
            with self.subTest(entry):
                found = self.scan(self.clean(**{entry: b'x'}))
                self.assertTrue(any(entry in item and '解包' in item for item in found), found)

    def test_M901_shipped_files_can_be_unpacked(self):
        # The names release.sh copies into share/ must pass the installer's own rule.
        script = (SCRIPTS / 'release.sh').read_text()
        listed = script.split('for file in install.py', 1)[1].split('; do', 1)[0].replace('\\\n', ' ').split()
        deploy = SCRIPTS.parent / 'deploy/master'
        names = ['install.py', *listed, *('configs/' + p.name for p in (deploy / 'configs').iterdir())]
        installer = (deploy / 'install-master.sh').read_text()
        self.assertIn("NAME = re.compile(r'" + scan.ENTRY_PART.pattern + "')", installer)
        for name in names:
            with self.subTest(name):
                self.assertTrue((deploy / name).is_file())
                self.assertTrue(all(scan.ENTRY_PART.fullmatch(part) for part in name.split('/')))

    def test_M905_private_key_inside_a_component_or_the_installer(self):
        key = private_key()
        found = self.scan(self.clean(**{'node/1.0.0/filebeat.tar.gz': tarball({'conf/x': key})}))
        self.assertTrue(any('filebeat.tar.gz!conf/x' in item for item in found), found)
        escaped = b"KEY='" + key.replace(b'\n', b'\\n') + b"'"
        self.assertTrue(self.scan(self.clean(), escaped))


class LicenseTest(unittest.TestCase):
    def test_M905_expressions(self):
        for good in ('MIT', '(MIT OR GPL-3.0-or-later)', '(CC-BY-4.0 AND MIT)', 'MPL-2.0'):
            self.assertTrue(licenses.allowed(good), good)
        for bad in ('GPL', 'AGPL', 'UNKNOWN', 'Unknown', 'MIT AND GPL-3.0-only', ''):
            self.assertFalse(licenses.allowed(bad), bad)
        self.assertEqual(licenses.classify('Mozilla Public License Version 2.0 ... GNU General Public License'), 'MPL-2.0')

    def test_M905_list_covers_linked_modules_only_and_stops_on_copyleft(self):
        information = ('x: go1.0\n\tpath\tx\n\tdep\tgithub.com/Example/Lib\tv1.0.0\th1:x\n'
                       '\tdep\tcdn-go\t(devel)\n\t=>\t../backend\t(devel)\n')
        with tempfile.TemporaryDirectory() as temporary:
            directory = Path(temporary) / 'github.com/!example/!lib@v1.0.0'
            directory.mkdir(parents=True)
            (directory / 'LICENSE').write_text('Mozilla Public License Version 2.0 TEXT')
            components = licenses.go_components(['program'], temporary, lambda _: information)
            self.assertEqual([c[1:4] for c in components], [('github.com/Example/Lib', 'v1.0.0', 'MPL-2.0')])
            text = licenses.document(components, [])
            self.assertIn('Mozilla Public License Version 2.0 TEXT', text)
            (directory / 'LICENSE').write_text('GNU GENERAL PUBLIC LICENSE')
            components = licenses.go_components(['program'], temporary, lambda _: information)
            with self.assertRaisesRegex(ValueError, 'github.com/Example/Lib'):
                licenses.document(components, [])

    def test_M905_web_packages(self):
        report = {'Unknown': [{'name': 'buffers', 'versions': ['0.1.1'], 'paths': ['/missing']}]}
        self.assertIn('未声明', licenses.document(licenses.web_components(report), []))
        report['Unknown'][0]['name'] = 'something-else'
        with contextlib.redirect_stdout(io.StringIO()), self.assertRaises(ValueError):
            licenses.document(licenses.web_components(report), [])


if __name__ == '__main__':
    unittest.main()
