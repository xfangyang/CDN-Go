import json
from pathlib import Path
import tempfile
import unittest

from m402_dns_stub import owned_state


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


if __name__ == '__main__':
    unittest.main()
