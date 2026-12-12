#!/usr/bin/env python3
"""Owner-authorized second WSL round; only this round's node resources mutate."""
import base64
import ast
import hashlib
import json
import os
import re
from pathlib import Path
import sys
import subprocess
import time
import uuid
import urllib.request

import m310_wsl_joint_runtime as joint
import m310_wsl_remote as ssh

joint.select_fixture()

EXTRA = r'''
elif action=='preflight':
 import platform,shutil,socket,time,errno
 def probe(args):
  try:
   p=subprocess.run(args,capture_output=True,text=True,timeout=15);return {'exit':p.returncode,'stdout':p.stdout,'stderr':p.stderr}
  except FileNotFoundError:return {'exit':127}
 paths={p:os.path.lexists(p) for p in ['/opt/cdn-go','/var/log/cdn-go','/data/cdn-cache','/etc/logrotate.d/cdn-go','/var/cdn-go-m310-logs']}
 assert not any(paths.values())
 waited=time.monotonic()
 for port in [80,443]:
  deadline=time.monotonic()+75
  while True:
   try:
    with socket.socket() as p:p.bind(('0.0.0.0',port))
    break
   except OSError as error:
    assert error.errno==errno.EADDRINUSE
    # Shared WSL network: await closed connections before the installer's
    # conservative non-reuse probe. A live listener still fails immediately.
    with socket.socket() as p:p.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1);p.bind(('0.0.0.0',port))
    assert time.monotonic()<deadline
    time.sleep(.25)
 waited=round((time.monotonic()-waited)*1000)
 for port in [80,443,18490,18492]:
  with socket.socket() as p:p.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1);p.bind(('0.0.0.0',port))
 print(json.dumps({'os':Path('/etc/os-release').read_text(),'pid1':Path('/proc/1/comm').read_text().strip(),'architecture':platform.machine(),'libc':platform.libc_ver(),'paths':paths,'closed_connection_wait_ms':waited,'listeners':probe(['ss','-H','-ltnp']),'ipset':probe(['ipset','list','-name']),'iptables':probe(['iptables','-S']),'ip6tables':probe(['ip6tables','-S'])}))
elif action=='prerequisites':
 marker();import tempfile
 added=[]
 with tempfile.TemporaryDirectory(prefix='cdn-go-m310-deps-',dir='/root') as work:
  paths=[]
  for row in v['packages']:
   status=subprocess.run(['dpkg-query','-W','-f=${db:Status-Status}',row['Package']],capture_output=True,text=True)
   if status.stdout.strip()=='installed':continue
   raw=base64.b64decode(row['contents']);assert digest_bytes(raw)==row['SHA256'] and len(raw)==int(row['Size'])
   path=Path(work)/Path(row['Filename']).name;path.write_bytes(raw);path.chmod(0o600);paths.append(str(path));added.append(row['Package'])
  if paths:command(['dpkg','--install',*paths],env=dict(os.environ,DEBIAN_FRONTEND='noninteractive'))
 network={name:command(args).strip() for name,args in [('ipset',['ipset','list','-name']),('iptables',['iptables','-S']),('ip6tables',['ip6tables','-S'])]}
 print(json.dumps({'added':added,'network':network}))
elif action=='active':
 marker();out=facts();out['active']={x:command(['systemctl','show','cdn-'+x+'.service','--property=ActiveState','--value']).strip() for x in ['agent','edge','filebeat']}
 out['current']=json.loads((agent/'state/config.json').read_text()) if (agent/'state/config.json').exists() else None
 out['filebeat_configured']=Path('/opt/cdn-go/filebeat/conf/running.sha256').exists()
 out['filebeat_uuid']=json.loads(Path('/opt/cdn-go/filebeat/data/meta.json').read_text()).get('uuid') if Path('/opt/cdn-go/filebeat/data/meta.json').exists() else None
 print(json.dumps(out))
elif action=='restart-agent':
 marker();command(['systemctl','restart','cdn-agent.service']);print(json.dumps({'agent':'restarted'}))
elif action=='pause-agent':
 marker();command(['systemctl','stop','cdn-agent.service']);print(json.dumps({'agent':'stopped for isolated test renderer; identity unchanged'}))
elif action=='timing':
 marker();path=agent/'bundles'/str(v['version'])/'timing.json';print(path.read_text())
elif action=='diagnostics':
 marker()
 print(command(['journalctl','--no-pager','-u','cdn-agent.service','-u','cdn-edge.service','-u','cdn-filebeat.service','-n','80']))
elif action=='fixture-program':
 marker();raw=base64.b64decode(v['program']);assert digest_bytes(raw)==v['sha256'];path=root/'fixture.test';path.write_bytes(raw);path.chmod(0o700);print(json.dumps({'fixture_program_sha256':v['sha256']}))
elif action=='fixture-apply':
 marker();env=dict(os.environ,CDN_M310_WSL_FIXTURE='1',CDN_M310_WSL_MODE=v['mode'],CDN_M310_WSL_VERSION=str(v['version']),CDN_M310_WSL_OUTPUT=str(root/'fixture-result.json'))
 print(command([str(root/'fixture.test'),'-test.run=^TestM310WSLJointApply$','-test.v'],env=env))
 print((root/'fixture-result.json').read_text())
elif action=='log-rows':
 marker();out={}
 for name in ['access.json','stream.json','waf.json']:
  rows=[]
  for p in sorted(Path('/var/cdn-go-m310-logs').glob(name+'*')):
   if p.is_file():
    for line in p.read_text().splitlines():
     row=json.loads(line)
     if name!='access.json' or '/TEST_ONLY_M310_WSL_JOINT/' in row.get('uri_path',''):rows.append(row)
  out[name]=rows
 print(json.dumps(out))
elif action=='restart-filebeat':
 marker();before=json.loads(Path('/opt/cdn-go/filebeat/data/meta.json').read_text())['uuid'];command(['systemctl','restart','cdn-filebeat.service']);print(json.dumps({'registry_uuid':before}))
elif action=='filebeat-privileges':
 marker();import re,urllib.error
 conf=Path('/opt/cdn-go/filebeat/conf');raw=(conf/'filebeat.yml').read_text()
 key=json.loads(re.search(r'^  api_key: (.+)$',raw,re.M)[1]);url=json.loads(re.search(r'^  hosts: (.+)$',raw,re.M)[1])[0]
 assert 'ssl.verification_mode: full' in raw
 ctx=ssl.create_default_context(cafile=str(conf/'es-ca.pem'))
 streams=['cdn-access','cdn-stream-access','cdn-waf']
 body={'cluster':['monitor','manage','manage_security'],'index':[{'names':streams,'privileges':['create_doc','read','write','manage','auto_configure','create_index']}]}
 headers={'Content-Type':'application/json','Authorization':'ApiKey '+base64.b64encode(key.encode()).decode()}
 req=urllib.request.Request(url+'/_security/user/_has_privileges',method='POST',data=json.dumps(body).encode(),headers=headers)
 with urllib.request.urlopen(req,context=ctx,timeout=12) as response:out=json.load(response)
 assert out['cluster']=={'monitor':True,'manage':False,'manage_security':False}
 for name in streams:
  assert out['index'][name]=={'create_doc':True,'read':False,'write':False,'manage':False,'auto_configure':False,'create_index':False}
 try:
  with urllib.request.urlopen(urllib.request.Request(url+'/cdn-access/_search?size=0',headers=headers),context=ctx,timeout=12):raise AssertionError('node key unexpectedly read logs')
 except urllib.error.HTTPError as error:assert error.code==403
 print(json.dumps({'tls_verification':'full','privileges':out,'search_denied':403}))
elif action=='rotate':
 marker();print(command(['logrotate','-f','-s',str(root/'logrotate.state'),'/etc/logrotate.d/cdn-go']))
 print(json.dumps({'rotated':[str(x) for x in Path('/var/cdn-go-m310-logs').glob('*.json-*')]}))
elif action=='cleanup-fixture-files':
 marker()
 for name in ['fixture.test','fixture-result.json','logrotate.state']:
  p=root/name
  if p.exists():assert p.is_file() and not p.is_symlink();p.unlink()
 print(json.dumps({'fixture_files':'removed'}))
elif action=='purge-residue':
 marker();out={}
 for base in [agent,Path('/opt/cdn-go/edge')]:
  if base.exists():
   for path in base.rglob('*'):
    info=path.lstat();out[str(path)]={'mode':oct(info.st_mode),'size':info.st_size,'inode':info.st_ino,'device':info.st_dev,'uid':info.st_uid,'link':os.readlink(path) if path.is_symlink() else None}
 print(json.dumps(out))
elif action=='restore-dependencies':
 assert not Path('/opt/cdn-go').exists()
 import re
 packages=v['packages']
 result=command(['apt-get','-s','--no-auto-remove','purge',*packages]) if packages else ''
 actual=re.findall(r'^(?:Remv|Purg) (\S+)',result,re.M);assert set(actual)==set(packages)
 if packages:command(['apt-get','-y','--no-auto-remove','purge',*packages],env=dict(os.environ,DEBIAN_FRONTEND='noninteractive'))
 print(json.dumps({'removed_packages':packages}))
elif action=='after-purge':
 assert not root.exists()
 assert not any(Path(p).exists() for p in ['/opt/cdn-go','/var/cdn-go-m310-logs','/etc/logrotate.d/cdn-go','/var/log/cdn-go','/data/cdn-cache'])
 out={name:command(args).strip() for name,args in [('ipset',['ipset','list','-name']),('iptables',['iptables','-S']),('ip6tables',['ip6tables','-S'])]}
 assert out==v['network']
 out['listeners']=command(['ss','-H','-ltnp'])
 if ':19000' in v['listeners']:assert ':19000' in out['listeners']
 import socket
 for port in [80,443,18490,18492]:
  with socket.socket() as p:p.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1);p.bind(('0.0.0.0',port))
 out['log_parent_mode']=oct(Path('/var/log').stat().st_mode & 0o777)
 print(json.dumps(out))
elif action=='cleanup-bootstrap-if-present':
 assert not Path('/opt/cdn-go').exists()
 if root.exists():
  marker();expected={'owner','ca.pem','public.pem','uninstall.sh','install.sh'}
  assert {p.name for p in root.iterdir()}==expected
  for name in expected:
   p=root/name;assert p.is_file() and not p.is_symlink();p.unlink()
  root.rmdir()
 print(json.dumps({'bootstrap':'removed'}))
'''
REMOTE = ssh.REMOTE.replace("def digest(p):", "def digest_bytes(raw):return hashlib.sha256(raw).hexdigest()\ndef digest(p):")
REMOTE = REMOTE.replace("else:raise RuntimeError('unknown WSL action')", EXTRA + "\nelse:raise RuntimeError('unknown WSL action')")


def target(port):
    return ssh.Target(port)


def call(t, value, action, **extra):
    prefix = 'joint-v' + str(extra['version']) if 'version' in extra else 'joint'
    return t.execute(REMOTE, dict(value, action=action, **extra), prefix)


def receipt_path(port):
    return joint.FINAL / ('node-' + str(port) + '.json')


def save(port, value):
    joint.private_json(receipt_path(port), value)


def open_api():
    api = joint.common.API()
    api.login()
    return api


def install(port):
    if receipt_path(port).exists():
        raise RuntimeError('existing receipt; recover the original node, never reissue')
    api = open_api()
    catalog = api.request('/api/admin/v1/node-releases')
    assert catalog['installationReady']
    t = target(port)
    value = {'run': uuid.uuid4().hex, 'bootstrap': catalog['bootstrap'], 'main_ip': '192.168.0.233' if port == 22 else '198.18.0.1'}
    saved = {'port': port, **value, 'phase': 'PREPARING'}
    try:
        before = call(t, value, 'preflight')[-1]
        saved['baseline'] = before
        save(port, saved)
        _, es_address = joint.es_state()
        t.forward((int(es_address.rsplit(':', 1)[1]),))
        value['files'] = {name: base64.b64encode(path.read_bytes()).decode() for name, path in {
            'ca.pem': joint.UI / 'master-tls/test-only-ca.pem',
            'public.pem': joint.UI / 'test-only-wsl-artifacts/test-only-release-public.pem',
            'uninstall.sh': joint.ROOT / 'deploy/node/uninstall.sh',
        }.items()}
        call(t, value, 'bootstrap')
        directory = joint.FINAL / 'dependencies' / str(port)
        rows = json.loads((directory / 'metadata.json').read_text())
        packages = [dict(row, contents=base64.b64encode((directory / Path(row['Filename']).name).read_bytes()).decode()) for row in rows]
        saved['prerequisites'] = call(t, value, 'prerequisites', packages=packages)[-1]
        save(port, saved)
        area = next(x for x in api.request('/api/admin/v1/areas')['items'] if x['enabled'])
        issued = api.request('/api/admin/v1/install-tokens', {'areaId': area['id'], 'releaseVersion': joint.VERSION})
        value['token'] = issued['token']
        saved['intent'] = issued['data']
        saved['token_sha256'] = hashlib.sha256(value['token'].encode()).hexdigest()
        saved['phase'] = 'ISSUED'
        save(port, saved)
        saved['facts'] = call(t, value, 'install')[-1]
        value.pop('token')
        saved['phase'] = 'INSTALLED'
        save(port, saved)
        print('PASS: joint node installed ' + str(saved['facts']['node_id']), flush=True)
    finally:
        t.close()


def configure_logs():
    api = open_api()
    url = '/api/admin/v1/scoped-settings/NGINX/GLOBAL/0'
    setting = api.request(url)
    body = {'revision': setting['revision'], 'valuesJson': json.dumps({'log_dir': '/var/cdn-go-m310-logs'}), 'updateMask': 'valuesJson'}
    request = urllib.request.Request('https://localhost:7806' + url, method='PUT', data=json.dumps(body).encode(), headers={'Content-Type': 'application/json', 'Authorization': 'Bearer ' + api.token})
    with urllib.request.urlopen(request, context=api.context, timeout=15) as response:
        result = json.load(response)
    joint.private_json(joint.FINAL / 'log-profile.json', {'path': '/var/cdn-go-m310-logs', 'reason': 'existing /var/log group-writable; do not change shared permissions', 'revision': result['revision']})
    print('configured explicit safe log directory via existing API; shared /var/log permissions unchanged')


def initialize(port):
    saved = json.loads(receipt_path(port).read_text())
    value = {k: saved[k] for k in ('run', 'bootstrap', 'main_ip')}
    t, api = target(port), open_api()
    node_id = str(saved['facts']['node_id'])
    try:
        _, es_address = joint.es_state()
        t.forward((int(es_address.rsplit(':', 1)[1]),))
        n = api.request('/api/admin/v1/nodes/' + node_id)
        if n['status'] == 'NODE_STATUS_PENDING_INIT' and not saved.get('operation_id'):
            op = api.request('/api/admin/v1/nodes/' + node_id + '/actions', {'revision': n['revision'], 'action': 'NODE_ACTION_INITIALIZE', 'areaId': n['areaId'], 'type': 'NODE_TYPE_L1'})
            saved['operation_id'] = op['id']
            save(port, saved)
        deadline = time.monotonic() + 90
        while True:
            op = api.request('/api/admin/v1/nodes/' + node_id + '/operation')
            if op.get('status') == 'DONE':
                break
            if time.monotonic() > deadline:
                joint.private_json(joint.FINAL / ('init-failure-' + str(port) + '.json'), op)
                call(t, value, 'diagnostics')
                raise RuntimeError('initialization did not converge; inspect operation and diagnostics')
            time.sleep(.5)
        call(t, value, 'restart-agent')
        deadline = time.monotonic() + 30
        while True:
            status = call(t, value, 'active')[-1]
            if all(x == 'active' for x in status['active'].values()) and status['filebeat_configured']:
                break
            if time.monotonic() > deadline:
                call(t, value, 'diagnostics')
                raise RuntimeError('initialized three services not active')
            time.sleep(1)
        saved.update(phase='INITIALIZED', initialization=op, initialized_status=status)
        save(port, saved)
        print('PASS: actual lifecycle initialization and all three systemd services active', flush=True)
    finally:
        t.close()


def update_name(api, node_id, name):
    node = api.request('/api/admin/v1/nodes/' + node_id)
    body = {'revision': node['revision'], 'data': {'name': name}, 'updateMask': 'name'}
    request = urllib.request.Request('https://localhost:7806/api/admin/v1/nodes/' + node_id,
              method='PUT', data=json.dumps(body).encode(),
              headers={'Content-Type': 'application/json', 'Authorization': 'Bearer ' + api.token})
    with urllib.request.urlopen(request, context=api.context, timeout=15) as response:
        return json.load(response)


def wait_publication(api, node_id, after, applied=True, timeout=15):
    deadline = time.monotonic() + timeout
    while True:
        state = api.request('/api/admin/v1/nodes/' + node_id + '/publication')
        version = int(state['desiredVersion'])
        if version > after and (not applied or (state['status'] == 'SYNCED' and int(state['appliedVersion']) == version)):
            return state
        if time.monotonic() > deadline:
            raise RuntimeError('publication did not converge: ' + json.dumps(state))
        time.sleep(.1)


def es_rows(node_id):
    result = {}
    for stream in ('cdn-access', 'cdn-stream-access', 'cdn-waf'):
        filters = [{'term': {'node_id': node_id}}]
        if stream == 'cdn-access':
            filters.append({'prefix': {'uri_path': '/TEST_ONLY_M310_WSL_JOINT/'}})
        status, value = joint.es_request('POST', '/' + stream + '/_search', {'size': 100, 'query': {'bool': {'filter': filters}}})
        if status != 200:
            raise RuntimeError('ES joint stream query failed: ' + str(status))
        result[stream] = [row['_source'] for row in value['hits']['hits']]
    return result


def assert_rows(rows, traffic):
    requests = [row for stage in traffic for row in stage['requests']]
    ids = sorted(x['request_id'] for x in requests)
    if sorted(x['request_id'] for x in rows['cdn-access']) != ids:
        return False
    blocked = sorted(x['request_id'] for x in requests if x['path'] == 'blocked')
    if sorted(x['request_id'] for x in rows['cdn-waf']) != blocked or len(rows['cdn-stream-access']) != len(traffic):
        return False
    if sorted(int(x['bytes_sent']) for x in rows['cdn-stream-access']) != sorted(x['stream_bytes'] for x in traffic):
        return False
    for row in rows['cdn-access']:
        req = {k.lower(): v for k, v in row.get('req_headers', {}).items()}
        resp = {k.lower(): v for k, v in row.get('resp_headers', {}).items()}
        if req.get('x-m310') != 'TEST_ONLY_REQUEST' or resp.get('x-m310') != 'TEST_ONLY_RESPONSE' or 'error' in row:
            raise RuntimeError('actual header flattening failed')
        if 'req_headers_json' in row or 'resp_headers_json' in row:
            raise RuntimeError('raw header intermediary leaked to ES')
    return True


def publication(port):
    saved = json.loads(receipt_path(port).read_text())
    if saved['phase'] != 'INITIALIZED':
        raise RuntimeError('inspect/resume current stage; cannot repeat a completed publication suite')
    value = {k: saved[k] for k in ('run', 'bootstrap', 'main_ip')}
    t, api = target(port), open_api()
    node_id = str(saved['facts']['node_id'])
    try:
        _, es_address = joint.es_state()
        t.forward((int(es_address.rsplit(':', 1)[1]),))
        if 'normal_publication' not in saved:
            before = api.request('/api/admin/v1/nodes/' + node_id + '/publication')
            started = time.monotonic()
            update_name(api, node_id, 'TEST_ONLY_M310_WSL_JOINT normal ' + str(port))
            normal = wait_publication(api, node_id, int(before['desiredVersion']), timeout=10)
            elapsed = time.monotonic() - started
            if elapsed >= 10:
                raise RuntimeError('save-request start to actual APPLIED exceeded ten seconds')
            saved['normal_publication'] = {'save_started_to_applied_ms': round(elapsed * 1000),
                'state': normal, 'agent_timing': call(t, value, 'timing', version=normal['appliedVersion'])[-1]}
            save(port, saved)
        normal = saved['normal_publication']['state']
        program = (joint.FINAL / 'fixture.test').read_bytes()
        call(t, value, 'fixture-program', program=base64.b64encode(program).decode(), sha256=hashlib.sha256(program).hexdigest())
        call(t, value, 'pause-agent')
        if 'rollback' not in saved:
            bad = api.request('/api/admin/v1/nodes/' + node_id + '/publication')
            if int(bad['desiredVersion']) == int(normal['desiredVersion']):
                update_name(api, node_id, 'TEST_ONLY_M310_WSL_JOINT syntax ' + str(port))
                bad = wait_publication(api, node_id, int(normal['desiredVersion']), applied=False)
            failed = call(t, value, 'fixture-apply', mode='syntax', version=bad['desiredVersion'])[-1]
            after = api.request('/api/admin/v1/nodes/' + node_id + '/publication')
            if after['status'] != 'FAILED' or after['lastError'] != 'CONFIG_SYNTAX_FAILED' or after['appliedVersion'] != normal['appliedVersion']:
                raise RuntimeError('failed signed configuration did not retain/report normal version')
            saved['rollback'] = {'fixture': failed, 'state': after}
            save(port, saved)
        traffic = saved.get('traffic', [])
        previous = int(traffic[-1]['version']) if traffic else int(saved['rollback']['state']['desiredVersion'])
        for stage in ('before-rotation', 'after-rotation'):
            if any(x.get('stage') == stage for x in traffic):
                if stage == 'before-rotation' and 'rotation' not in saved:
                    saved['rotation'] = call(t, value, 'rotate')[-1]
                    save(port, saved)
                continue
            update_name(api, node_id, 'TEST_ONLY_M310_WSL_JOINT ' + stage + ' ' + str(port))
            ready = wait_publication(api, node_id, previous, applied=False)
            result = call(t, value, 'fixture-apply', mode='traffic', version=ready['desiredVersion'])[-1]
            result['stage'] = stage
            traffic.append(result)
            previous = int(ready['desiredVersion'])
            saved['traffic'] = traffic
            save(port, saved)
            if stage == 'before-rotation':
                saved['rotation'] = call(t, value, 'rotate')[-1]
                save(port, saved)
        deadline = time.monotonic() + 45
        while True:
            rows = es_rows(node_id)
            if assert_rows(rows, traffic):
                break
            if time.monotonic() > deadline:
                call(t, value, 'diagnostics')
                raise RuntimeError('actual Filebeat did not converge to exact three-stream fixture set')
            time.sleep(1)
        saved['filebeat_registry'] = call(t, value, 'restart-filebeat')[-1]
        time.sleep(12)
        replay = es_rows(node_id)
        if not assert_rows(replay, traffic):
            raise RuntimeError('Filebeat registry restart lost/replayed original documents')
        saved['es_rows'] = replay
        # Restore the installed production Agent; next actual publication removes
        # all local routing fixtures without changing their signed base contract.
        call(t, value, 'restart-agent')
        update_name(api, node_id, 'TEST_ONLY_M310_WSL_JOINT final normal ' + str(port))
        restored = wait_publication(api, node_id, previous, timeout=10)
        status = call(t, value, 'active')[-1]
        if not all(x == 'active' for x in status['active'].values()):
            raise RuntimeError('final original three services did not recover')
        if status['filebeat_uuid'] != saved['filebeat_registry']['registry_uuid']:
            raise RuntimeError('Filebeat registry identity changed across restart')
        saved.update(phase='VERIFIED', final_publication=restored, final_status=status)
        call(t, value, 'cleanup-fixture-files')
        save(port, saved)
        print('PASS: normal timed publication, syntax rollback, real three streams/rotation/registry and original production Agent restored', flush=True)
    finally:
        t.close()


def purge(port):
    saved = json.loads(receipt_path(port).read_text())
    if saved['phase'] not in ('VERIFIED', 'NODE_PURGED'):
        raise RuntimeError('complete and inspect the original joint evidence before purge')
    value = {k: saved[k] for k in ('run', 'bootstrap', 'main_ip')}
    t, api = target(port), open_api()
    node_id = str(saved['facts']['node_id'])
    try:
        _, address = joint.es_state()
        t.forward((int(address.rsplit(':', 1)[1]),))
        before = api.request('/api/admin/v1/nodes/' + node_id)
        if saved['phase'] == 'VERIFIED':
            saved['filebeat_privileges'] = call(t, value, 'filebeat-privileges')[-1]
            current = call(t, value, 'active')[-1]
            for field in ('node_id', 'credential_sha256', 'components_sha256', 'owner'):
                assert current[field] == saved['facts'][field]
            saved['purge'] = call(t, value, 'purge', expected={k: current[k] for k in saved['facts']})[-1]
            saved['phase'] = 'NODE_PURGED'
            save(port, saved)
        call(t, value, 'cleanup-bootstrap-if-present')
        saved['after_purge'] = call(t, value, 'after-purge', network=saved['prerequisites']['network'], listeners=saved['baseline']['listeners'].get('stdout', ''))[-1]
        saved['removed_dependencies'] = call(t, value, 'restore-dependencies', packages=saved['prerequisites']['added'])[-1]
        after = api.request('/api/admin/v1/nodes/' + node_id)
        if after['id'] != before['id'] or after['status'] != before['status']:
            raise RuntimeError('local purge changed remote node lifecycle')
        saved.update(phase='PURGED', remote_record_retained={'id': after['id'], 'status': after['status']})
        save(port, saved)
        print('PASS: initialized node purged, original environment restored, remote lifecycle retained', flush=True)
    finally:
        t.close()


def reuse():
    api = open_api()
    nodes = api.request('/api/admin/v1/nodes')
    intents = api.request('/api/admin/v1/install-tokens')
    assert int(nodes['total']) == 2 and int(intents['total']) == 2
    result, identities = [], []
    for port in (22, 22001):
        saved = json.loads(receipt_path(port).read_text())
        assert saved['phase'] == 'PURGED'
        assert saved['final_status']['filebeat_uuid'] == saved['filebeat_registry']['registry_uuid']
        node_id = str(saved['facts']['node_id'])
        node = api.request('/api/admin/v1/nodes/' + node_id)
        intent = api.request('/api/admin/v1/install-tokens/' + str(saved['intent']['id']))
        pub = api.request('/api/admin/v1/nodes/' + node_id + '/publication')
        assert node['status'] == saved['remote_record_retained']['status'] == 'NODE_STATUS_ENABLED'
        assert node['mainIp'] == saved['main_ip'] and intent['consumedNodeId'] == node_id
        assert pub['status'] == 'SYNCED' and pub['appliedVersion'] == saved['final_publication']['appliedVersion']
        rows = es_rows(node_id)
        assert assert_rows(rows, saved['traffic'])
        identities.append(saved['facts']['credential_sha256'])
        result.append({'port': port, 'node_id': node_id, 'normal_save_to_applied_ms': saved['normal_publication']['save_started_to_applied_ms'],
                       'final_version': pub['appliedVersion'], 'fixture_documents': {k: len(v) for k, v in rows.items()},
                       'remote_purged': True})
    assert len(set(identities)) == 2
    assert sorted(x['node_id'] for x in result) == ['9331001', '9331002']
    catalog = api.request('/api/admin/v1/node-releases')
    assert catalog['installationReady'] and catalog['items'][0]['version'] == joint.VERSION
    materials = json.loads((joint.FINAL / 'materials.json').read_text())
    release = joint.UI / 'test-only-wsl-artifacts' / joint.VERSION
    for row in materials['files']:
        raw = (release / row['name']).read_bytes()
        assert hashlib.sha256(raw).hexdigest() == row['sha256'] and len(raw) == row['size']
    joint.private_json(joint.FINAL / 'reuse-result.json', {'nodes': result, 'nodes_total': nodes['total'],
                       'intents_total': intents['total'], 'evidence': 'WSL auxiliary only; dual true VM pending',
                       'mutation': 'no issuance, initialization, publication, traffic or reinstallation'})
    print('PASS: original two purged nodes, consumed intents, signed packages and exact three-stream documents reused', flush=True)


def check_files():
    root = joint.ROOT
    for name in ('m310_wsl_joint_remote.py', 'm310_wsl_joint_runtime.py', 'm310_wsl_remote.py'):
        ast.parse((root / 'scripts/tests' / name).read_text(), filename=name)
    ast.parse(REMOTE, filename='joint embedded remote')
    docs = [root / 'docs' / name for name in ('00_master-plan.md', 'UNKNOWN.md', 'plans/M3.md', 'progress.md',
            'specs/node-install.md', 'validation/M3-10-wsl-joint.md', 'validation/M3-10-dataset.md')]
    for path in docs:
        for link in re.findall(r'\[[^\]]*\]\(([^)\s]+)\)', path.read_text()):
            if re.match(r'[a-zA-Z]+://', link) or link.startswith('#'):
                continue
            destination = link.split('#')[0]
            if destination and not (path.parent / destination).exists():
                raise RuntimeError('missing local document: ' + destination)
    master = (root / 'docs/00_master-plan.md').read_text()
    assert '- [ ] M3-10 ' in master and '- [x] M3-10 ' not in master
    credentials = json.loads(re.sub(r'\{\s*,', '{', Path(os.environ['CDN_M310_SSH_CREDENTIALS_FILE']).read_text(), count=1))
    secrets = [value for item in credentials.values() if isinstance(item, dict)
               for key, value in item.items() if 'password' in key and isinstance(value, str) and len(value) >= 6]
    es = json.loads((joint.REVIEW / 'M3-07-final/es/private.json').read_text())
    runtime = json.loads((joint.UI / 'runtime.json').read_text())
    secrets.extend([es['master_password'], runtime['password']])
    changed = set(subprocess.check_output(['git', 'diff', '--name-only', 'HEAD', '--'], cwd=root, text=True).splitlines())
    changed.update(subprocess.check_output(['git', 'ls-files', '--others', '--exclude-standard'], cwd=root, text=True).splitlines())
    files = [root / name for name in changed if (root / name).is_file()]
    files.extend((joint.LOGS).glob('joint*.log'))
    for path in files:
        raw = path.read_bytes()
        for secret in set(secrets):
            if not secret.startswith('TEST_ONLY') and secret.encode() in raw:
                raise RuntimeError('unredacted private credential in ' + str(path.relative_to(root)))
    go_files = ['agent/internal/apply/' + name for name in ('runtime.go', 'runtime_ownership_test.go', 'wsl_integration_test.go')]
    assert not subprocess.check_output(['gofmt', '-l', *go_files], cwd=root, text=True).strip()
    subprocess.run(['git', 'diff', '--check'], cwd=root, check=True)
    print('PASS: controller/remote syntax, document references, unchecked M3-10, changed/untracked files and joint log secret scan, gofmt and git diff --check', flush=True)


if __name__ == '__main__':
    try:
        if sys.argv[1:] == ['check-files']:
            check_files()
            raise SystemExit(0)
        if sys.argv[1:] == ['reuse']:
            reuse()
            raise SystemExit(0)
        if len(sys.argv) != 3 or sys.argv[2] not in ('22', '22001'):
            raise RuntimeError('usage: m310_wsl_joint_remote.py install|configure-logs|initialize|publication|purge 22|22001')
        port = int(sys.argv[2])
        if sys.argv[1] == 'install':
            install(port)
        elif sys.argv[1] == 'configure-logs':
            configure_logs()
        elif sys.argv[1] == 'initialize':
            initialize(port)
        elif sys.argv[1] == 'publication':
            publication(port)
        elif sys.argv[1] == 'purge':
            purge(port)
        else:
            raise RuntimeError('unknown joint action')
    except (RuntimeError, OSError, subprocess.SubprocessError) as error:
        print('M3-10 WSL joint: ' + str(error), file=sys.stderr)
        raise SystemExit(1)
