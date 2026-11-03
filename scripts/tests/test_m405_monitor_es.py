"""M4-05: owned ES role repair must refuse unrelated privilege additions."""
import copy
import unittest

from m405_monitor_es import canonical_role, master_role


class MonitorESRoleTest(unittest.TestCase):
    def test_monitor_scope_has_only_required_backing_privileges(self):
        role = master_role()
        self.assertEqual(role['indices'][-1], {
            'names': ['.ds-cdn-monitor-result-*'],
            'privileges': ['index', 'read', 'view_index_metadata'],
            'allow_restricted_indices': False,
        })
        normalized = canonical_role(role)
        reordered = copy.deepcopy(role)
        reordered['cluster'].reverse()
        reordered['indices'].reverse()
        for item in reordered['indices']:
            item['privileges'].reverse()
        self.assertEqual(normalized, canonical_role(reordered))

    def test_foreign_role_permissions_are_never_overwritten(self):
        for name in ('applications', 'global', 'run_as', 'remote_indices', 'remote_cluster', 'restriction'):
            with self.subTest(field=name):
                role = master_role()
                role[name] = {'FAKE_EXTERNAL_PRIVILEGE': True}
                with self.assertRaisesRegex(RuntimeError, '^M405_ES_ROLE_NOT_OWNED$'):
                    canonical_role(role)

    def test_document_security_and_restricted_scope_are_refused(self):
        for name, value in (('field_security', {'grant': ['fake']}), ('query', {'match_all': {}}), ('allow_restricted_indices', True)):
            with self.subTest(field=name):
                role = master_role()
                role['indices'][-1][name] = value
                with self.assertRaisesRegex(RuntimeError, '^M405_ES_ROLE_NOT_OWNED$'):
                    canonical_role(role)


if __name__ == '__main__':
    unittest.main()
