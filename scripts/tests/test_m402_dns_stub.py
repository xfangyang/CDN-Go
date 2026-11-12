import json
from pathlib import Path
import tempfile
import unittest
from urllib.error import HTTPError
from urllib.request import ProxyHandler, Request, build_opener

from m402_dns_stub import owned_state, start


class DailyDNSProtocolOwnership(unittest.TestCase):
    def test_current_namespace_and_foreign_material(self):
        run_id = 'a' * 24
        with tempfile.TemporaryDirectory() as temporary:
            directory = Path(temporary).resolve() / ('browser-dns-' + run_id)
            directory.mkdir(mode=0o700)
            state = directory / 'native-dns.json'
            state.write_text(json.dumps({'records': {}, 'creates': 0, 'updates': 0, 'deletes': 0}))
            state.chmod(0o600)
            receipt = directory / 'fixture-owner.json'
            owner = {'runId': run_id, 'parentRunId': 'b' * 24, 'suite': 'dns',
                     'directory': str(directory), 'database': 'cdn_go_e2e_dns',
                     'containers': ['cdn-go-e2e-' + run_id + '-postgres']}
            receipt.write_text(json.dumps(owner))
            receipt.chmod(0o600)
            self.assertEqual(owned_state(state, run_id), state)
            for field, value in [('runId', 'b' * 24), ('parentRunId', ''),
                                 ('suite', 'M4-02-final'), ('database', 'cdn_go_m402'),
                                 ('directory', str(directory.parent)),
                                 ('containers', ['historical-postgres'])]:
                with self.subTest(field=field):
                    modified = {**owner, field: value}
                    receipt.write_text(json.dumps(modified))
                    with self.assertRaisesRegex(ValueError, 'namespace mismatch'):
                        owned_state(state, run_id)
            receipt.write_text(json.dumps(owner))
            state.chmod(0o644)
            with self.assertRaisesRegex(ValueError, 'state file is unsafe'):
                owned_state(state, run_id)
            state.chmod(0o600)
            state.unlink()
            state.symlink_to(receipt)
            with self.assertRaisesRegex(ValueError, 'owner path mismatch'):
                owned_state(state, run_id)

    def test_native_record_effects_stay_in_the_selected_zone(self):
        with tempfile.TemporaryDirectory() as temporary:
            state = Path(temporary) / 'native-dns.json'
            state.write_text(json.dumps({'records': {}, 'creates': 0, 'updates': 0, 'deletes': 0}))
            state.chmod(0o600)
            server = start(state, 0)
            try:
                origin = f'http://127.0.0.1:{server.server_port}/client/v4/zones'
                client = build_opener(ProxyHandler({}))

                def call(method, path='', **data):
                    body = json.dumps(data).encode() if data else None
                    request = Request(origin + path, data=body, method=method,
                                      headers={'Authorization': 'Bearer FAKE_M402_TEST'})
                    try:
                        with client.open(request, timeout=2) as response:
                            return response.status, json.load(response)['result']
                    except HTTPError as error:
                        with error:
                            return error.code, None

                _, m402 = call('GET', '?name=example.test')
                _, packages = call('GET', '?name=example.co.uk')
                m402_id, package_id = m402[0]['id'], packages[0]['id']
                self.assertEqual(m402_id, 'FAKE_M402_ZONE')
                self.assertNotEqual(m402_id, package_id)
                m402_path = f'/{m402_id}/dns_records'
                package_path = f'/{package_id}/dns_records'
                status, m402_record = call('POST', m402_path, name='same.example.test',
                                           content='192.0.2.10', type='A', ttl=600)
                self.assertEqual(status, 200)
                status, package_record = call('POST', package_path, name='same.example.co.uk',
                                              content='192.0.2.11', type='A', ttl=600)
                self.assertEqual(status, 200)
                self.assertEqual(call('GET', m402_path), (200, [m402_record]))
                self.assertEqual(call('GET', package_path), (200, [package_record]))

                foreign = f"{m402_path}/{package_record['id']}"
                for method in ('GET', 'PATCH', 'DELETE'):
                    self.assertEqual(call(method, foreign)[0], 404)
                self.assertEqual(call('PATCH', m402_path, name=m402_record['name'])[0], 404)
                self.assertEqual(call('DELETE', m402_path)[0], 404)
                self.assertEqual(call('POST', m402_path, name=package_record['name'])[0], 400)
                own = f"{m402_path}/{m402_record['id']}"
                self.assertEqual(call('PATCH', own, name=package_record['name'])[0], 400)
                self.assertEqual(call('GET', own), (200, m402_record))
                self.assertEqual(call('GET', package_path), (200, [package_record]))

                self.assertEqual(call('PATCH', own, content='192.0.2.12', ttl=600)[0], 200)
                self.assertEqual(call('DELETE', own), (200, {'id': m402_record['id']}))
                self.assertEqual(call('POST', m402_path, name='unknown.example.test',
                                      content='192.0.2.40', type='A', ttl=600)[0], 500)
                _, remaining = call('GET', m402_path)
                self.assertEqual([record['name'] for record in remaining], ['unknown.example.test'])
                self.assertEqual(call('GET', package_path), (200, [package_record]))
                self.assertEqual(json.loads(state.read_text())['zoneEffects'], {
                    m402_id: {'creates': 2, 'updates': 1, 'deletes': 1},
                    package_id: {'creates': 1, 'updates': 0, 'deletes': 0},
                })
            finally:
                server.shutdown()
                server.server_close()


if __name__ == '__main__':
    unittest.main()
