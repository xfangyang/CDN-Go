import importlib.util
from pathlib import Path
import unittest


spec = importlib.util.spec_from_file_location('e2e_reuse', Path(__file__).parents[1] / 'e2e' / 'reuse.py')
reuse = importlib.util.module_from_spec(spec)
spec.loader.exec_module(reuse)


class RetainedDatabaseTests(unittest.TestCase):
    def test_m208_dynamic_ports_keep_credentials_database_and_other_listeners(self):
        raw = '''server:
  rest:
    addr: "127.0.0.1:7794"
  asynq:
    uri: "redis://127.0.0.1:50002/1"
data:
  database:
    source: "postgres://test_only:TEST-ONLY-password%40value@127.0.0.1:50001/cdn_go_e2e?sslmode=disable"
  redis:
    addr: "127.0.0.1:50002"
storage:
  root_dir: "/test-only/50001/files"
'''
        updated, dsn = reuse.refresh_config(raw, '127.0.0.1:51001', '127.0.0.1:51002')
        self.assertEqual(dsn, 'postgres://test_only:TEST-ONLY-password%40value@127.0.0.1:51001/cdn_go_e2e?sslmode=disable')
        self.assertIn('uri: "redis://127.0.0.1:51002/1"', updated)
        self.assertIn('  redis:\n    addr: "127.0.0.1:51002"', updated)
        self.assertIn('addr: "127.0.0.1:7794"', updated)
        self.assertIn('root_dir: "/test-only/50001/files"', updated)

    def test_m208_license_database_and_external_destination_rejection(self):
        raw = 'data:\n  database:\n    source: "postgres://test_only:TEST-ONLY-password@127.0.0.1:50001/cdn_go_e2e_license?sslmode=disable"\n'
        _, dsn = reuse.refresh_config(raw, '127.0.0.1:51001', '127.0.0.1:51002')
        self.assertIn('/cdn_go_e2e_license?', dsn)
        with self.assertRaisesRegex(ValueError, 'loopback'):
            reuse.refresh_config(raw.replace('127.0.0.1:50001', 'external.example.invalid:5432'), '127.0.0.1:51001', '127.0.0.1:51002')
