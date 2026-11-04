"""M4-06 fixture ownership, retained-data and process boundaries."""
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import m406_l2_runtime as runtime


class L2FixtureGuardsTest(unittest.TestCase):
    def test_M406_foreign_resource_inventory_rejected_before_any_docker_call(self):
        with tempfile.TemporaryDirectory(prefix='m406-ownership-') as directory:
            final = Path(directory)
            state = {'task': 'M4-06', 'runId': 'a' * 24,
                     'containers': ['historical-postgres'], 'volumes': ['historical-data']}
            (final / 'ownership.json').write_text(json.dumps(state))
            (final / 'PENDING').touch()
            with patch.object(runtime, 'FINAL', final), patch.object(runtime, 'run') as run:
                with self.assertRaisesRegex(RuntimeError, 'inventory mismatch'):
                    runtime.ownership()
                run.assert_not_called()

    def test_M406_wrong_task_label_rejected_without_mutation(self):
        with tempfile.TemporaryDirectory(prefix='m406-labels-') as directory:
            final = Path(directory)
            prefix = 'cdn-go-e2e-' + 'a' * 24
            containers = [prefix + '-postgres', prefix + '-redis']
            state = {'task': 'M4-06', 'runId': 'a' * 24, 'containers': containers,
                     'volumes': [name + '-data' for name in containers]}
            (final / 'ownership.json').write_text(json.dumps(state))
            (final / 'PENDING').touch()
            before = (final / 'ownership.json').read_bytes()
            with patch.object(runtime, 'FINAL', final), patch.object(runtime, 'run', return_value='a' * 24 + '|M4-05') as run:
                with self.assertRaisesRegex(RuntimeError, 'ownership labels changed'):
                    runtime.ownership()
                self.assertEqual(run.call_args.args[0][1], 'inspect')
                self.assertEqual((final / 'ownership.json').read_bytes(), before)

    def test_M406_stale_supervisor_never_signals_a_reused_pid(self):
        with tempfile.TemporaryDirectory(prefix='m406-stop-') as directory:
            final = Path(directory)
            receipt = {'runId': 'a' * 24, 'pid': 1234}
            (final / 'services.pid').write_text(json.dumps(receipt))
            with patch.object(runtime, 'FINAL', final), patch.object(runtime, 'ownership', return_value={'runId': 'a' * 24}), patch.object(runtime.os, 'kill') as kill, patch.object(runtime.time, 'monotonic', side_effect=[0, 26]):
                with self.assertRaisesRegex(RuntimeError, 'supervisor did not finish'):
                    runtime.stop_services()
                kill.assert_not_called()
                self.assertEqual(json.loads((final / 'services.stop').read_text()), receipt)
                self.assertEqual(json.loads((final / 'services.pid').read_text()), receipt)

    def test_M406_active_services_block_trust_changes(self):
        with tempfile.TemporaryDirectory(prefix='m406-tls-') as directory:
            final = Path(directory)
            (final / 'services.pid').write_text('{"pid":1234}')
            with patch.object(runtime, 'FINAL', final), patch.object(runtime, 'ownership'), patch.object(runtime, 'run') as run:
                with self.assertRaisesRegex(RuntimeError, 'stop M406 services'):
                    runtime.renew_trust()
                run.assert_not_called()

    def test_M406_retained_dependencies_block_reinitialization(self):
        with tempfile.TemporaryDirectory(prefix='m406-retained-') as directory:
            final = Path(directory)
            (final / 'dependencies.json').write_text('{"retained":true}')
            with patch.object(runtime, 'FINAL', final), patch.object(runtime, 'ownership'), patch.object(runtime, 'run') as run:
                with self.assertRaisesRegex(RuntimeError, 'already finalized'):
                    runtime.finish_stores()
                run.assert_not_called()


if __name__ == '__main__':
    unittest.main()
