"""M9-01 / §11.1: the 9200 whitelist driver, with a stand-in for nft."""
import json
import re
import socket
import sys
import tempfile
import threading
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(HERE))
import es_firewall  # noqa: E402
import generate  # noqa: E402


class FakeNft:
    """Keeps what the last ruleset declared and lists it back like `nft -j`."""

    def __init__(self, forget=False, fail=False):
        self.sets, self.applied, self.forget, self.fail = {}, [], forget, fail

    def __call__(self, args, data=None):
        if args[0] == '-f':
            if self.fail:
                raise ValueError('nft failed')
            text = data.decode()
            self.applied.append(text)
            for name, body in re.findall(r'set (\w+) \{(.*?)\n\t\}', text, re.S):
                found = re.search(r'elements = \{ (.*) \}', body)
                self.sets[name] = found.group(1).split(', ') if found else []
            return b''
        listing = [{'metainfo': {}}, {'table': {'name': 'cdn_go_es'}}]
        for name, elements in self.sets.items():
            listing.append({'set': {'name': name, **({'elem': elements[1:] if self.forget else elements} if elements else {})}})
        for verdict in ('accept', 'accept', 'accept', 'drop'):
            listing.append({'rule': {'chain': 'input', 'expr': [{'match': {}}, {verdict: None}]}})
        return json.dumps({'nftables': listing}).encode()


class DriverTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.directory = Path(temporary.name)

    def request(self, *addresses):
        return json.dumps(es_firewall.desired(list(addresses))).encode()

    def test_M901_applies_reads_back_and_remembers(self):
        nft = FakeNft()
        raw = self.request('192.0.2.2', '192.0.2.1', '2001:db8::1', '192.0.2.1')
        answer = json.loads(es_firewall.serve(raw, self.directory, nft))
        self.assertEqual(answer, {**json.loads(raw), 'readback': True})
        self.assertIn('elements = { 192.0.2.1, 192.0.2.2 }', nft.applied[0])
        self.assertIn('tcp dport 9200 drop', nft.applied[0])
        self.assertIn('iifname "lo" accept', nft.applied[0])
        # A reboot loses the kernel rules; the same addresses come back.
        booted = FakeNft()
        es_firewall.restore(self.directory, booted)
        self.assertEqual(booted.applied, nft.applied)

    def test_M901_nothing_allowed_still_closes_the_port(self):
        nft = FakeNft()
        es_firewall.serve(self.request(), self.directory, nft)
        self.assertNotIn('elements', nft.applied[0])
        self.assertIn('tcp dport 9200 drop', nft.applied[0])

    def test_M901_only_single_addresses_and_port_9200(self):
        good = es_firewall.desired(['192.0.2.1'])
        for change in ({'port': 22}, {'schema_version': 2}, {'extra': 1}, {'source_ips': ['0.0.0.0/0']},
                       {'source_ips': ['0.0.0.0']}, {'source_ips': ['224.0.0.1']}, {'source_ips': ['fe80::1%eth0']},
                       {'source_ips': ['192.0.2.1 }; flush ruleset; {']}, {'source_ips': '192.0.2.1'}):
            nft = FakeNft()
            with self.subTest(change), self.assertRaises(ValueError):
                es_firewall.serve(json.dumps({**good, **change}).encode(), self.directory, nft)
            self.assertEqual(nft.applied, [])
        self.assertFalse((self.directory / 'desired.json').exists())

    def test_M901_failure_or_wrong_read_back_is_not_remembered(self):
        for nft in (FakeNft(fail=True), FakeNft(forget=True)):
            with self.assertRaises(ValueError):
                es_firewall.serve(self.request('192.0.2.1', '192.0.2.2'), self.directory, nft)
            self.assertFalse((self.directory / 'desired.json').exists())

    def test_M901_client_relays_over_the_socket(self):
        path = str(self.directory / 'driver.sock')
        nft = FakeNft()
        with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as listener:
            listener.bind(path)
            listener.listen(1)

            def answer():
                connection, _ = listener.accept()
                with connection:
                    raw = b''
                    while block := connection.recv(65536):
                        raw += block
                    connection.sendall(es_firewall.serve(raw, self.directory, nft).encode())

            server = threading.Thread(target=answer)
            server.start()
            raw = self.request('192.0.2.9')
            self.assertTrue(json.loads(es_firewall.client(raw, path))['readback'])
            server.join(5)
        with self.assertRaises(OSError):
            es_firewall.client(raw, path + '.absent')

    def test_M901_units(self):
        units = generate.firewall_units(Path('/opt/cdn-go'))
        self.assertEqual(set(units), set(generate.FIREWALL_UNITS))
        for content in units.values():
            self.assertNotIn('@ROOT@', content)
        self.assertIn('ListenStream=' + es_firewall.SOCKET + '\n', units['cdn-master-es-firewall.socket'])
        self.assertIn('SocketGroup=cdn-master\nSocketMode=0660', units['cdn-master-es-firewall.socket'])
        self.assertIn('Before=network-pre.target elasticsearch.service', units['cdn-master-es-firewall-restore.service'])
        self.assertNotIn('NET_ADMIN', ''.join(generate.units(Path('/opt/cdn-go')).values()))


if __name__ == '__main__':
    unittest.main()
