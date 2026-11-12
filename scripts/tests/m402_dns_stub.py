"""M4-02 loopback Cloudflare protocol fixture; never contacts an external provider."""
import json
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from tempfile import NamedTemporaryFile
from threading import Thread, Lock
from urllib.parse import urlsplit, parse_qs


ZONES = {'example.test': 'FAKE_M402_ZONE', 'example.co.uk': 'FAKE_M402_PACKAGE_ZONE'}
ZONE_NAMES = {identifier: name for name, identifier in ZONES.items()}


def in_zone(record, zone):
    name = record.get('name') if record else None
    return isinstance(name, str) and (name == zone or name.endswith('.' + zone))


def record_effect(state, zone_id, action):
    state[action] += 1
    counts = state.setdefault('zoneEffects', {}).setdefault(zone_id, {'creates': 0, 'updates': 0, 'deletes': 0})
    counts[action] += 1


def save_state(path, state):
    # Readers of the fixture evidence see a complete state during other-zone writes.
    output = NamedTemporaryFile(mode='w', dir=path.parent, delete=False)
    temporary = Path(output.name)
    try:
        with output:
            json.dump(state, output, indent=2)
        temporary.replace(path)
    finally:
        temporary.unlink(missing_ok=True)


def start(path, port=7807):
    lock = Lock()

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *_):
            pass  # Authorization and request bodies never enter logs.

        def dispatch(self):
            if self.command == 'GET' and self.path == '/healthz':
                self.send_response(200)
                self.send_header('Content-Length', '0')
                self.end_headers()
                return
            if not self.headers.get('Authorization', '').startswith('Bearer FAKE_M402_'):
                self.send_error(403)
                return
            query = urlsplit(self.path)
            parts = query.path.strip('/').split('/')
            with lock:
                state = json.loads(path.read_text())
                result = []
                if self.command == 'GET' and parts == ['client', 'v4', 'zones']:
                    name = parse_qs(query.query).get('name', ['example.test'])[0]
                    if name in ZONES:
                        result = [{'id': ZONES[name], 'name': name}]
                elif (len(parts) in (5, 6) and parts[:3] == ['client', 'v4', 'zones']
                      and parts[3] in ZONE_NAMES and parts[4] == 'dns_records'):
                    zone_id, zone = parts[3], ZONE_NAMES[parts[3]]
                    record_id = parts[5] if len(parts) == 6 else None
                    records = state['records']
                    existing = records.get(record_id)
                    if (self.command in ('PATCH', 'DELETE') or record_id is not None) and not in_zone(existing, zone):
                        self.send_error(404)
                        return
                    if self.command == 'GET':
                        result = existing if record_id is not None else [
                            record for record in records.values() if in_zone(record, zone)
                        ]
                    elif self.command in ('POST', 'PATCH'):
                        if self.command == 'POST' and record_id is not None:
                            self.send_error(404)
                            return
                        body = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
                        record = {**(existing or {}), **body}
                        if not in_zone(record, zone):
                            self.send_error(400)
                            return
                        if self.command == 'POST':
                            record_effect(state, zone_id, 'creates')
                            record_id = 'FAKE_M402_NATIVE_' + str(state['creates'])
                        else:
                            record_effect(state, zone_id, 'updates')
                        result = records[record_id] = {**record, 'id': record_id}
                        save_state(path, state)
                        if self.command == 'POST' and record['name'] == 'unknown.example.test':
                            self.send_response(500)
                            self.send_header('Content-Length', '0')
                            self.end_headers()
                            return  # Native object exists, create acknowledgment was lost.
                    elif self.command == 'DELETE':
                        record_effect(state, zone_id, 'deletes')
                        del records[record_id]
                        result = {'id': record_id}
                        save_state(path, state)
                else:
                    self.send_error(404)
                    return
                body = json.dumps({'success': True, 'errors': [], 'result': result,
                                   'result_info': {'page': 1, 'total_pages': 1, 'total_count': len(result) if isinstance(result, list) else 1}}).encode()
                self.send_response(200)
                self.send_header('Content-Type', 'application/json')
                self.send_header('Content-Length', str(len(body)))
                self.end_headers()
                self.wfile.write(body)

        do_GET = do_POST = do_PATCH = do_DELETE = dispatch

    server = ThreadingHTTPServer(('127.0.0.1', port), Handler)
    Thread(target=server.serve_forever, daemon=True).start()
    return server


def owned_state(path, run_id):
    """The daily gate must never point this writer at a retained review group."""
    import re

    path = Path(path)
    if (not re.fullmatch(r'[a-f0-9]{24}', run_id) or not path.is_absolute()
            or path.name != 'native-dns.json' or path.is_symlink()
            or path.parent.is_symlink()):
        raise ValueError('DNS fixture owner path mismatch')
    owner_file = path.parent / 'fixture-owner.json'
    if owner_file.is_symlink() or owner_file.stat().st_mode & 0o777 != 0o600:
        raise ValueError('DNS fixture owner file is unsafe')
    owner = json.loads(owner_file.read_text())
    if (owner.get('runId') != run_id or owner.get('suite') != 'dns'
            or owner.get('database') != 'cdn_go_e2e_dns'
            or owner.get('directory') != str(path.parent)
            or path.parent.name != 'browser-dns-' + run_id
            or not re.fullmatch(r'[a-f0-9]{24}', owner.get('parentRunId', ''))
            or any(not name.startswith('cdn-go-e2e-' + run_id + '-')
                   for name in owner.get('containers', []))):
        raise ValueError('DNS fixture namespace mismatch')
    if path.stat().st_mode & 0o777 != 0o600:
        raise ValueError('DNS fixture state file is unsafe')
    return path


if __name__ == '__main__':
    import argparse
    import signal
    from threading import Event

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--state', required=True)
    parser.add_argument('--port', type=int, required=True)
    parser.add_argument('--owner-run-id', required=True)
    options = parser.parse_args()
    if not 1 <= options.port <= 65535:
        parser.error('loopback port must be explicit')
    state_file = owned_state(options.state, options.owner_run_id)
    server = start(state_file, options.port)
    stopped = Event()
    signal.signal(signal.SIGTERM, lambda *_: stopped.set())
    signal.signal(signal.SIGINT, lambda *_: stopped.set())
    try:
        stopped.wait()
    finally:
        server.shutdown()
        server.server_close()
