"""M4-05 retained probe snapshots never bind or change completed evidence."""
import io
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import m405_monitor_runtime as runtime


class MonitorSnapshotTest(unittest.TestCase):
    def test_reference_adapter_is_required_on_every_retained_master_service(self):
        with tempfile.TemporaryDirectory(prefix='m405-references-') as directory:
            ui = Path(directory)
            receipt = {'runId': 'a' * 24}
            (ui / 'references.json').write_text(json.dumps(receipt))
            manifest = {'runId': receipt['runId'], 'services': {
                name: {'environment': {'CDN_M405_REFERENCE_FILE': str(ui / 'references.json')}}
                for name in ('master HTTPS api', 'master task', 'master migrate')}}
            with patch.object(runtime, 'UI', ui):
                (ui / 'reuse.json').write_text(json.dumps(manifest))
                runtime.require_reference_environment(receipt)
                for name in manifest['services']:
                    with self.subTest(service=name):
                        environment = manifest['services'][name]['environment']
                        saved = environment.pop('CDN_M405_REFERENCE_FILE')
                        (ui / 'reuse.json').write_text(json.dumps(manifest))
                        with self.assertRaisesRegex(RuntimeError, 'adapter environment missing'):
                            runtime.require_reference_environment(receipt)
                        environment['CDN_M405_REFERENCE_FILE'] = saved

    def test_snapshot_reuse_requires_every_completed_business_checkpoint(self):
        complete = {'protocolsDone': ['HTTP', 'HTTPS', 'TCP', 'PING'],
                    'processesRegistered': True, 'restartVerified': True,
                    'routeStage': 'RECOVERED', 'bandwidthStage': 'RECOVERED',
                    'bandwidthDuplicateVerified': True}
        with tempfile.TemporaryDirectory(prefix='m405-checkpoints-') as directory:
            state = Path(directory) / 'live-monitor-state.json'
            with patch.object(runtime, 'UI', Path(directory)):
                state.write_text(json.dumps(complete))
                runtime.require_completed_probes()
                for key in complete:
                    with self.subTest(missing=key):
                        state.write_text(json.dumps({k: v for k, v in complete.items() if k != key}))
                        with self.assertRaisesRegex(RuntimeError, 'physical probes, restart and historical target-state checkpoints required'):
                            runtime.require_completed_probes()

    def test_snapshot_stop_checks_only_its_local_listeners(self):
        connected = []
        response = io.BytesIO(b'{"stopping":true}')
        response.status = 200
        with patch.object(runtime, 'ownership', return_value={'runId': 'a' * 24}), patch.object(runtime.urllib.request, 'urlopen', return_value=response), patch('socket.socket') as sockets:
            probe = sockets.return_value.__enter__.return_value
            probe.connect_ex.side_effect = lambda address: connected.append(address) or 111
            runtime.stop_runtime(without_probes=True)
        self.assertEqual(connected, [('127.0.0.1', port) for port in (7832, 7833, 7834, 7835, 7836)])

    def test_snapshot_only_never_binds_or_mutates_history(self):
        with tempfile.TemporaryDirectory(prefix='m405-snapshot-') as directory:
            probe = Path(directory)
            data = {'task': 'M4-05', 'runId': 'a' * 24, 'address': '192.0.2.1',
                    'httpRequests': 7, 'httpsRequests': 5, 'tcpConnections': 3}
            state = probe / 'state.json'
            state.write_text(json.dumps(data))
            before = state.read_bytes()
            with patch.object(runtime, 'PROBE', probe), patch.object(runtime, 'ownership', return_value={'runId': 'a' * 24}), patch.object(runtime, 'ThreadingHTTPServer', side_effect=AssertionError('must not bind')):
                instance = runtime.ProbeRuntime(snapshot_only=True)
                self.assertEqual(instance.snapshot(), data)
                with self.assertRaisesRegex(RuntimeError, 'history is read-only'):
                    instance.change({'httpStatus': 503})
                instance.close()
            self.assertEqual(before, state.read_bytes())


if __name__ == '__main__':
    unittest.main()
