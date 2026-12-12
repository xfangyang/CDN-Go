#!/usr/bin/env python3
"""Explicitly authorized M3-10 install/register/repair/purge on two WSL endpoints.

Passwords are read only from the owner-provided private file named by
CDN_M310_SSH_CREDENTIALS_FILE; neither passwords nor install tokens enter argv
or logs. This is auxiliary evidence, never dual-real-VM acceptance.
"""
import base64
import hashlib
import json
import os
from pathlib import Path
import re
import shlex
import subprocess
import sys
import tempfile
import time
import uuid

import m310_wsl_runtime as fixture

REMOTE = r'''
import base64,hashlib,json,os,ssl,subprocess,sys,urllib.request
from pathlib import Path
v=json.load(sys.stdin)
root=Path('/root/cdn-go-m310-wsl-'+v['run'])
agent=Path('/opt/cdn-go/agent')
def digest(p):return hashlib.sha256(Path(p).read_bytes()).hexdigest()
def command(args,env=None,expected=0):
 r=subprocess.run(args,env=env,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=480)
 output=r.stdout+r.stderr
 if v.get('token'):output=output.replace(v['token'].encode(),b'[REDACTED]')
 if r.returncode!=expected:
  sys.stdout.buffer.write(output);sys.stdout.flush()
  raise RuntimeError('WSL step command failed: '+Path(args[0]).name+' exit='+str(r.returncode))
 return output.decode()
def marker():
 assert root.is_dir() and not root.is_symlink() and (root/'owner').read_text()==v['run']
def facts():
 identity=json.loads((agent/'state/identity.json').read_text())
 return {'node_id':identity['node_id'],'identity_sha256':digest(agent/'state/identity.json'),
         'credential_sha256':digest(agent/'conf/credential'),
         'components_sha256':digest(agent/'install/components.json'),
         'owner':json.loads((agent/'install/ownership.json').read_text())['owner']}
action=v['action']
if action=='bootstrap':
 assert not root.exists() and not Path('/opt/cdn-go').exists()
 root.mkdir(mode=0o700);(root/'owner').write_text(v['run']);(root/'owner').chmod(0o600)
 for name,raw in v['files'].items():
  assert name in ('ca.pem','public.pem','uninstall.sh')
  p=root/name;p.write_bytes(base64.b64decode(raw));p.chmod(0o600)
 ca=root/'ca.pem';der=ssl.PEM_cert_to_DER_cert(ca.read_text());assert hashlib.sha256(der).hexdigest()==v['bootstrap']['caSha256']
 der=subprocess.check_output(['openssl','pkey','-pubin','-in',str(root/'public.pem'),'-outform','DER']);assert hashlib.sha256(der).hexdigest()==v['bootstrap']['releasePublicKeySha256']
 ctx=ssl.create_default_context(cafile=str(ca))
 opener=urllib.request.build_opener(urllib.request.ProxyHandler({}),urllib.request.HTTPSHandler(context=ctx))
 with opener.open(v['bootstrap']['masterUrl']+'/agent/install.sh',timeout=20) as response:raw=response.read(2<<20)
 assert hashlib.sha256(raw).hexdigest()==v['bootstrap']['installerSha256']
 (root/'install.sh').write_bytes(raw);(root/'install.sh').chmod(0o700)
 print(json.dumps({'bootstrap':'verified','script_sha256':hashlib.sha256(raw).hexdigest()}))
elif action=='install':
 marker();env=dict(os.environ,CDN_AGENT_INSTALL_TOKEN=v['token'])
 print(command(['sh',str(root/'install.sh'),'--master',v['bootstrap']['masterUrl'],'--ca-file',str(root/'ca.pem'),'--ca-sha256',v['bootstrap']['caSha256'],'--release-public-key',str(root/'public.pem'),'--main-ip',v['main_ip']],env))
 print(json.dumps(facts()))
elif action=='status':
 marker();out=facts()
 out['services']={name:command(['systemctl','show',name,'--property=ActiveState,SubState,LoadState,UnitFileState','--no-pager']).strip() for name in ('cdn-agent.service','cdn-edge.service','cdn-filebeat.service')}
 out['agent_version']=command([str(agent/'bin/cdn-agent'),'--version']).strip()
 out['filebeat_version']=command(['/opt/cdn-go/filebeat/bin/filebeat','version']).strip()
 out['openresty']=command(['/opt/cdn-go/edge/runtime/nginx/sbin/nginx','-V']).strip()
 print(json.dumps(out))
elif action=='duplicate':
 marker();before=facts();out=command(['sh',str(root/'install.sh')],expected=1)
 assert 'NODE_ALREADY_INSTALLED_USE_REPAIR' in out and facts()==before
 print(json.dumps({'duplicate':'rejected; original identity retained'}))
elif action=='repair':
 marker();assert facts()==v['expected']
 command(['systemctl','stop','cdn-agent.service'])
 before=facts();bindings=json.loads((agent/'install/components.json').read_text())
 # Damage only an owned program inode and remove only its bound shipper cache.
 p=agent/'bin/cdn-agent';record=json.loads((agent/'install/ownership.json').read_text())['files'][str(p)];assert p.stat().st_ino==record['inode'] and p.stat().st_dev==record['device']
 with p.open('r+b') as f:f.write(b'TEST_ONLY_M310_DAMAGED_PROGRAM')
 binding=next(x for x in bindings if x['component']=='filebeat');cached=agent/'install/artifacts'/binding['sha256'];assert digest(cached)==binding['sha256'];cached.unlink()
 print(command(['sh',str(root/'install.sh'),'--repair']))
 assert facts()==before and digest(cached)==binding['sha256']
 binary=next(x for x in bindings if x['component']=='agent');assert digest(p)==binary['sha256']
 print(json.dumps({'repair':'same identity and exact combination; missing Filebeat fetched with node HMAC','facts':facts()}))
elif action=='purge':
 marker();assert facts()==v['expected']
 print(command(['sh',str(root/'uninstall.sh'),'--purge-data']))
 paths=['/opt/cdn-go','/var/log/cdn-go','/data/cdn-cache','/etc/logrotate.d/cdn-go']
 for path in paths:assert not os.path.lexists(path),path
 for name in ('cdn-agent.service','cdn-edge.service','cdn-filebeat.service'):
  assert command(['systemctl','show',name,'--property=LoadState','--value']).strip()=='not-found'
 print(json.dumps({'purge':'complete','removed':paths,'remote_node_record':'retained in master'}))
elif action=='cleanup-bootstrap':
 marker();assert not Path('/opt/cdn-go').exists()
 expected={'owner','ca.pem','public.pem','uninstall.sh','install.sh'}
 assert {p.name for p in root.iterdir()}==expected
 for name in expected:
  p=root/name;assert p.is_file() and not p.is_symlink();p.unlink()
 root.rmdir();print(json.dumps({'bootstrap':'removed'}))
else:raise RuntimeError('unknown WSL action')
'''


class Target:
    def __init__(self, port):
        path = Path(os.environ['CDN_M310_SSH_CREDENTIALS_FILE']).resolve(strict=True)
        if path.is_symlink() or path.stat().st_mode & 0o077:
            raise RuntimeError('SSH credential file must be private')
        values = json.loads(re.sub(r'\{\s*,', '{', path.read_text(), count=1))
        self.item = values['192.168.0.233:' + str(port)]
        self.port = port
        self.secrets = [x for k, x in self.item.items() if 'password' in k and x]
        self.work = tempfile.TemporaryDirectory(prefix='cdn-go-m310-ssh-')
        askpass = Path(self.work.name) / 'askpass.py'
        askpass.write_text("#!/usr/bin/env python3\nimport json,os,re\nfrom pathlib import Path\nv=json.loads(re.sub(r'\\{\\s*,','{',Path(os.environ['CDN_M310_SSH_CREDENTIALS_FILE']).read_text(),count=1))\nprint(v[os.environ['CDN_M310_SSH_ENDPOINT']]['ssh_password'])\n")
        askpass.chmod(0o700)
        self.env = dict(os.environ, SSH_ASKPASS=str(askpass), SSH_ASKPASS_REQUIRE='force', DISPLAY=':0', CDN_M310_SSH_ENDPOINT='192.168.0.233:' + str(port))
        self.args = ['ssh', '-T', '-p', str(port), '-o', 'StrictHostKeyChecking=yes', '-o', 'UserKnownHostsFile=/private/tmp/cdn-go-m310-known-hosts-' + str(port), '-o', 'ConnectTimeout=12', '-o', 'NumberOfPasswordPrompts=1', '-o', 'PreferredAuthentications=password,keyboard-interactive']
        self.host = self.item['user'] + '@192.168.0.233'
        self.tunnel = None
        self.tunnel_log = None

    def forward(self, extra_ports=()):
        self.tunnel_log = tempfile.TemporaryFile()
        forwards = []
        for port in (7808, *extra_ports):
            if not isinstance(port, int) or port < 1024 or port > 65535:
                raise RuntimeError('invalid fixture forwarding port')
            forwards += ['-R', '127.0.0.1:' + str(port) + ':127.0.0.1:' + str(port)]
        self.tunnel = subprocess.Popen(self.args + ['-o', 'ExitOnForwardFailure=yes', '-o', 'ServerAliveInterval=15', '-o', 'ServerAliveCountMax=2', '-N', *forwards, self.host], env=self.env, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=self.tunnel_log)
        time.sleep(1)
        if self.tunnel.poll() is not None:
            raise RuntimeError('WSL communication tunnel failed')

    def step(self, payload):
        return self.execute(REMOTE, payload, 'wsl')

    def execute(self, code, payload, prefix):
        if payload.get('token'):
            self.secrets.append(payload['token'])
        command = 'sudo -k -S -p ' + shlex.quote('') + ' -- python3 -c ' + shlex.quote(code)
        data = (self.item.get('sudo_password') or self.item['ssh_password']).encode() + b'\n' + json.dumps(payload).encode()
        result = subprocess.run(self.args + [self.host, command], input=data, env=self.env, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=600)
        output = result.stdout + result.stderr
        for secret in self.secrets:
            output = output.replace(secret.encode(), b'[REDACTED]')
        name = prefix + '-' + str(self.port) + '-' + payload['action']
        (fixture.LOGS / (name + '.log')).write_bytes(output)
        print(name + ': exit=' + str(result.returncode), flush=True)
        if result.returncode:
            raise RuntimeError('WSL step failed; inspect ' + name + '.log')
        return [json.loads(line) for line in output.decode().splitlines() if line.startswith('{')]

    def close(self):
        if self.tunnel and self.tunnel.poll() is None:
            self.tunnel.terminate()
            try:
                self.tunnel.wait(timeout=10)
            except subprocess.TimeoutExpired:
                self.tunnel.kill()
                self.tunnel.wait()
        if self.tunnel_log:
            self.tunnel_log.close()
        self.work.cleanup()


def run(port, resume=False):
    if port not in (22, 22001):
        raise RuntimeError('only the two owner-authorized WSL endpoints are allowed')
    api = fixture.API()
    api.login()
    catalog = api.request('/api/admin/v1/node-releases')
    if not catalog.get('installationReady') or catalog['items'][0]['version'] != fixture.VERSION:
        raise RuntimeError('actual package catalog/bootstrap not ready')
    area = next(x for x in api.request('/api/admin/v1/areas')['items'] if x['enabled'])
    receipt = fixture.FINAL / ('node-' + str(port) + '.json')
    if receipt.exists() and not resume:
        raise RuntimeError('existing WSL receipt: inspect/recover it, never issue a replacement token')
    if resume and not receipt.exists():
        raise RuntimeError('resume requires an existing installation receipt')
    target = Target(port)
    value = {'run': uuid.uuid4().hex, 'bootstrap': catalog['bootstrap']}
    try:
        target.forward()
        if resume:
            saved = json.loads(receipt.read_text())
            if saved['phase'] not in ('INSTALLED', 'REPAIRED') or saved['port'] != port:
                raise RuntimeError('inspect incomplete installation manually; cannot issue a replacement token')
            value.update(run=saved['run'], main_ip=saved['main_ip'])
            facts = saved['facts']
            current = target.step(dict(value, action='status'))[-1]
            if any(current[key] != val for key, val in facts.items()):
                raise RuntimeError('remote identity differs from the existing receipt')
        else:
            value['files'] = {name: base64.b64encode(path.read_bytes()).decode() for name, path in {
                'ca.pem': fixture.UI / 'master-tls/test-only-ca.pem',
                'public.pem': fixture.UI / 'test-only-wsl-artifacts/test-only-release-public.pem',
                'uninstall.sh': fixture.ROOT / 'deploy/node/uninstall.sh',
            }.items()}
            target.step(dict(value, action='bootstrap'))
            issued = api.request('/api/admin/v1/install-tokens', {'areaId': area['id'], 'releaseVersion': fixture.VERSION})
            value['token'] = issued['token']
            value['main_ip'] = '192.168.0.233' if port == 22 else '198.18.0.1'
            # Keep only the intent/hash, never the raw one-time token.
            saved = {'run': value['run'], 'port': port, 'main_ip': value['main_ip'], 'intent': issued['data'], 'token_sha256': hashlib.sha256(value['token'].encode()).hexdigest(), 'phase': 'ISSUED'}
            fixture.private_json(receipt, saved)
            facts = target.step(dict(value, action='install'))[-1]
            del value['token']
            saved.update(facts=facts, phase='INSTALLED')
            fixture.private_json(receipt, saved)
        node = api.request('/api/admin/v1/nodes/' + str(facts['node_id']))
        if node['status'] != 'NODE_STATUS_PENDING_INIT':
            raise RuntimeError('registration did not retain PENDING_INIT state')
        status = target.step(dict(value, action='status'))[-1]
        if 'ActiveState=active' not in status['services']['cdn-agent.service']:
            raise RuntimeError('Agent systemd service inactive')
        if status['agent_version'] != fixture.VERSION:
            raise RuntimeError('wrong actual Agent version')
        saved['status'] = status
        if saved['phase'] == 'INSTALLED':
            target.step(dict(value, action='duplicate'))
            target.step(dict(value, action='repair', expected=facts))
        after = target.step(dict(value, action='status'))[-1]
        if 'ActiveState=active' not in after['services']['cdn-agent.service']:
            raise RuntimeError('repaired Agent service inactive')
        if api.request('/api/admin/v1/nodes/' + str(facts['node_id']))['id'] != node['id']:
            raise RuntimeError('repair changed node identity')
        saved['phase'] = 'REPAIRED'
        fixture.private_json(receipt, saved)
        target.step(dict(value, action='purge', expected=facts))
        target.step(dict(value, action='cleanup-bootstrap'))
        # A local purge never deletes the master record or releases its slot.
        if api.request('/api/admin/v1/nodes/' + str(facts['node_id']))['id'] != node['id']:
            raise RuntimeError('local purge changed master node lifecycle')
        saved['phase'] = 'PURGED'
        saved['evidence'] = 'WSL auxiliary only; dual real VM acceptance pending'
        fixture.private_json(receipt, saved)
        print('PASS: WSL ' + str(port) + ' install/register/repair/purge', flush=True)
    finally:
        target.close()


if __name__ == '__main__':
    try:
        if len(sys.argv) not in (2, 3) or not sys.argv[1].isdigit() or (len(sys.argv) == 3 and sys.argv[2] != '--resume'):
            raise RuntimeError('usage: m310_wsl_remote.py 22|22001 [--resume] (requires explicit owner authorization)')
        run(int(sys.argv[1]), len(sys.argv) == 3)
    except (RuntimeError, OSError, subprocess.SubprocessError) as error:
        print('M3-10 WSL: ' + str(error), file=sys.stderr)
        raise SystemExit(1)
