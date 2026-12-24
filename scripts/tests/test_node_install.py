"""M3-10 / U-049/U-050/U-053: isolated policy and lifecycle fault tests."""
import argparse
import base64
import contextlib
import copy
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path
import stat
import subprocess
import tarfile
import tempfile
import time
import unittest
import ssl
import hmac
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from unittest.mock import patch, Mock

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location("node_install", ROOT / "deploy/node/install.py")
n = importlib.util.module_from_spec(spec)
spec.loader.exec_module(n)
REAL_MASTER_GUARD = n.master_guard

class NodeInstallTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory(prefix="cdn-m310-fixture-")
        self.addCleanup(self.directory.cleanup)
        self.root = Path(self.directory.name).resolve()
        self.base = self.root / "opt/cdn-go"
        self.agent = self.base / "agent"
        self.edge = self.base / "edge"
        self.beat = self.base / "filebeat"
        self.manifest = self.agent / "install/ownership.json"
        def safe(path):
            path = Path(path)
            if not path.is_absolute() or str(path) != os.path.normpath(path) or not path.is_relative_to(self.root):
                n.fail("NODE_PATH_INVALID")
            for part in [path, *path.parents]:
                if part == self.root.parent:
                    break
                if part.is_symlink():
                    n.fail("NODE_PATH_UNSAFE")
            return path
        for name,value in {"BASE":self.base,"AGENT":self.agent,"EDGE":self.edge,"BEAT":self.beat,"MANIFEST":self.manifest,"UNITS":self.root/"etc/systemd/system","ROTATION":self.root/"etc/logrotate.d/cdn-go","safe_path":safe}.items():
            p = patch.object(n,name,value);p.start();self.addCleanup(p.stop)
        self.manifest.parent.mkdir(parents=True,mode=0o700)
        self.install = n.Installation();self.install.save()
        self.commands = []
        def runner(args,env=None):
            self.commands.append(args)
            return b"not-found\n" if args[0] == "systemctl" and "show" in args else b""
        p=patch.object(n,"run",runner);p.start();self.addCleanup(p.stop)
        p=patch.object(n,"master_guard",lambda: None);p.start();self.addCleanup(p.stop)

    def private(self,path,data=b"TEST_ONLY"):
        path.parent.mkdir(parents=True,mode=0o700,exist_ok=True)
        path.write_bytes(data);path.chmod(0o600)
        return path

    def failure(self,code,fn,*args,**kwargs):
        with self.assertRaisesRegex(n.Failure,code): fn(*args,**kwargs)

    def test_M310_U053_families_new_versions_and_negative_capabilities(self):
        systems=[("ubuntu","22.04"),("ubuntu","26.04"),("ubuntu","28.04"),("debian","12"),("debian","13.7"),("rhel","8.10"),("rocky","10.1"),("almalinux","9.7"),("ol","8.10"),("centos","10"),("fedora","44"),("opensuse-leap","16.0")]
        for distro,version in systems:
            with self.subTest(distro=distro,version=version):
                fact=n.supported(f'ID={distro}\nVERSION_ID={version}\nNAME="CentOS Stream"',"x86_64")
                self.assertEqual(fact["certification"],"NOT_VERIFIED")
        for raw,arch in [('ID=ubuntu\nVERSION_ID=20.04',"x86_64"),('ID=derivative\nID_LIKE=ubuntu\nVERSION_ID=26.04',"x86_64"),('ID=alpine\nVERSION_ID=3.22',"x86_64"),('ID=ubuntu\nVERSION_ID=26.04',"aarch64"),('ID=centos\nVERSION_ID=9\nNAME=CentOS Linux',"x86_64"),('ID=fedora\nVERSION_ID=44\nVERSION=44 Prerelease',"x86_64")]:
            with self.subTest(raw=raw,arch=arch):
                with self.assertRaises(n.Failure): n.supported(raw,arch)
        args=[("glibc","2.28"),(3,9),True,1<<30,{k:True for k in ("openssl","systemctl","logrotate","ipset","iptables","ip6tables")},()]
        n.capabilities(*args)
        cases=[(0,("musl","1.2")),(0,("glibc","2.27")),(1,(3,8)),(2,False),(3,(1<<30)-1),(4,{}),(5,(443,))]
        for index,value in cases:
            with self.subTest(index=index,value=value):
                mutated=args.copy();mutated[index]=value
                with self.assertRaises(n.Failure):n.capabilities(*mutated)

    def test_M310_U049_ordinary_uninstall_retains_identity_and_new_install_refuses(self):
        credential=self.agent/"conf/credential";binary=self.agent/"bin/cdn-agent"
        self.install.write(credential,b"TEST_ONLY_CREDENTIAL",True)
        self.install.write(binary,b"TEST_ONLY_PROGRAM")
        identity=self.agent/"state/identity.json";self.install.write(identity,b"{}",True)
        with contextlib.redirect_stdout(io.StringIO()):n.uninstall()
        self.assertTrue(credential.exists());self.assertFalse(binary.exists())
        self.assertEqual(credential.stat().st_mode&0o777,0o600)
        args=argparse.Namespace(repair=False)
        self.failure("NODE_ALREADY_INSTALLED_USE_REPAIR",n.Installation().install,args)

    def test_M310_U049_purge_never_follows_links_and_retries_partial_failures(self):
        one=self.agent/"bin/one";two=self.agent/"bin/two"
        self.install.write(one,b"TEST_ONLY_ONE");self.install.write(two,b"TEST_ONLY_TWO")
        outside=self.private(self.root/"other-product",b"TEST_ONLY_FOREIGN")
        one.unlink();one.symlink_to(outside)
        with contextlib.redirect_stdout(io.StringIO()),contextlib.redirect_stderr(io.StringIO()):
            self.failure("NODE_UNINSTALL_PARTIAL",n.uninstall,True)
        self.assertEqual(outside.read_bytes(),b"TEST_ONLY_FOREIGN")
        self.assertFalse(two.exists());self.assertTrue(self.manifest.exists())
        self.assertTrue(one.is_symlink())
        one.unlink()
        with contextlib.redirect_stdout(io.StringIO()):n.uninstall(True)
        self.assertFalse(self.manifest.exists())

    def test_M310_U049_foreign_file_inside_owned_directory_is_retained(self):
        path=self.agent/"state/owned.json";self.install.write(path,b"{}",True)
        foreign=self.private(path.parent/"foreign.json",b"TEST_ONLY_FOREIGN")
        with contextlib.redirect_stdout(io.StringIO()),contextlib.redirect_stderr(io.StringIO()):
            self.failure("NODE_UNINSTALL_PARTIAL",n.uninstall,True)
        self.assertTrue(foreign.exists());self.assertTrue(self.manifest.exists())

    def test_R_NODE_07_agent_refreshed_uninstaller_is_still_owned(self):
        program=self.agent/"bin/uninstall.sh";self.install.write(program,b"TEST_ONLY_INSTALLED",mode=0o700)
        # What the Agent does after an upgrade: a new file, recorded without a digest.
        replacement=self.private(program.parent/"next",b"TEST_ONLY_UPGRADED");os.replace(replacement,program)
        info=program.lstat()
        self.install.journal["files"][str(program)]={"device":info.st_dev,"inode":info.st_ino,"retain":False};self.install.save()
        n.Installation().write(program,b"TEST_ONLY_REPAIRED",mode=0o700)  # repair may still rewrite it
        with contextlib.redirect_stdout(io.StringIO()):n.uninstall(True)
        self.assertFalse(program.exists());self.assertFalse(self.manifest.exists())

    # U-111: stock Ubuntu ships /var/log as root:syslog 0775; the Agent already accepts exactly this.
    def test_M310_U111_only_root_owned_system_group_directories_may_be_group_writable(self):
        def info(kind,mode,uid=0,gid=110):
            return argparse.Namespace(st_mode=kind|mode,st_uid=uid,st_gid=gid)
        self.assertFalse(n.unsafe_component(info(stat.S_IFDIR,0o775)))
        self.assertFalse(n.unsafe_component(info(stat.S_IFDIR,0o755,uid=65534,gid=65534)))
        for bad in (info(stat.S_IFDIR,0o777),info(stat.S_IFDIR,0o775,uid=1000),info(stat.S_IFDIR,0o775,gid=1000),
                    info(stat.S_IFREG,0o660),info(stat.S_IFLNK,0o755)):
            with self.subTest(mode=oct(bad.st_mode),uid=bad.st_uid,gid=bad.st_gid):
                self.assertTrue(n.unsafe_component(bad))

    # U-111 (owner 2026-12-23): purge empties the cache directories this installation created.
    def test_M310_U111_purge_empties_owned_cache_directories_without_leaving_them(self):
        cache=self.root/"var/cache/cdn-go";data=self.root/"var/cache/cdn-go-data"
        self.install.mkdir(cache);self.install.mkdir(data)
        outside=self.private(self.root/"other-product/keep",b"TEST_ONLY_FOREIGN")
        self.private(cache/"0a1b2c",b"TEST_ONLY_CACHED");self.private(cache/"proxy_temp/1/part",b"x")
        self.private(data/"cc/CLICK/1.png",b"x");(cache/"link").symlink_to(outside.parent)
        with contextlib.redirect_stdout(io.StringIO()) as out:n.uninstall(True)
        self.assertIn("CACHE_CONTENTS "+str(cache),out.getvalue())
        self.assertFalse(cache.exists());self.assertFalse(data.exists());self.assertFalse(self.manifest.exists())
        self.assertEqual(outside.read_bytes(),b"TEST_ONLY_FOREIGN")

    def test_M310_U111_purge_leaves_preexisting_and_replaced_cache_directories_alone(self):
        shared=self.root/"srv/shared";mine=self.private(shared/"mine",b"TEST_ONLY_FOREIGN")
        data=self.root/"srv/shared-data";self.install.mkdir(data);self.private(data/"cc/pool",b"x")
        replaced=self.root/"var/replaced";twin=self.root/"var/replaced-data"
        self.install.mkdir(replaced);self.install.mkdir(twin)
        replaced.rename(self.root/"var/moved");foreign=self.private(replaced/"foreign",b"TEST_ONLY_FOREIGN")
        with contextlib.redirect_stdout(io.StringIO()),contextlib.redirect_stderr(io.StringIO()):
            self.failure("NODE_UNINSTALL_PARTIAL",n.uninstall,True)
        self.assertTrue(mine.exists());self.assertTrue(foreign.exists())
        self.assertFalse(data.exists());self.assertFalse(twin.exists())

    def test_M310_U111_purge_never_empties_the_directory_holding_the_journal(self):
        self.install.mkdir(self.agent);self.install.mkdir(self.base/"agent-data")
        self.assertNotIn(str(self.agent),n.cache_directories(n.Installation()))

    def test_M310_U044_unconfirmed_spool_deadline_cannot_be_reset(self):
        minute=int(time.time())//60*60-120
        path=self.agent/f"usage-spool/{minute}-site.json"
        self.private(path,json.dumps({"minute":minute,"kind":"site","cursor":0,"rows":[{"TEST_ONLY":True}],"released":True,"expired":False}).encode())
        self.failure("NODE_UNCONFIRMED_USAGE_BLOCKS_PURGE",n.purge_guard,minute+60+86400-1)
        n.purge_guard(minute+60+86400)
        self.assertTrue(path.exists())
        self.private(path,b"{}")
        self.failure("NODE_USAGE_SPOOL_CORRUPT",n.purge_guard)

    def test_M310_U050_repair_rejects_new_parameters_pending_upgrade_and_missing_identity(self):
        args=argparse.Namespace(repair=True,token_file="new",master=None,main_ip=None,ca_file=None,ca_sha256=None,release_public_key=None)
        self.failure("NODE_REPAIR_REJECTS_NEW_PARAMETERS",self.install.install,args)
        args.token_file=None
        self.failure("NODE_REPAIR_IDENTITY_REQUIRED",self.install.install,args)
        self.private(self.agent/"state/identity.json",b'{"node_id":"1"}')
        self.private(self.agent/"conf/agent.yaml",b'{}')
        self.private(self.agent/"install/components.json",b'[]')
        self.private(self.agent/"upgrades/active.json",b'{"phase":"HEALTHY"}')
        self.failure("NODE_REPAIR_UPGRADE_PENDING",self.install.install,args)
        self.failure("NODE_UPGRADE_RECOVERY_REQUIRED",n.uninstall)

    def test_M310_U050_repair_of_a_configured_node_does_not_ask_to_initialize_again(self):
        self.assertIn("initialization required",self.cached_repair(b'{"node_id":"7","installation_id":"TEST_ONLY_SAME"}'))
        output=self.cached_repair(b'{"node_id":"7","installation_id":"TEST_ONLY_SAME","applied_version":"3"}')
        self.assertIn("NODE_REPAIR_COMPLETE",output)
        self.assertNotIn("initialization required",output)

    def test_M310_U050_cached_repair_preserves_identity_without_token_or_download(self):
        self.cached_repair(b'{"node_id":"7","installation_id":"TEST_ONLY_SAME"}')

    def cached_repair(self,identity_json):
        identity=self.private(self.agent/"state/identity.json",identity_json)
        credential=self.private(self.agent/"conf/credential",b"TEST_ONLY_CREDENTIAL")
        before=(identity.read_bytes(),credential.read_bytes())
        cfg={"master_url":"https://test.invalid","ca_file":str(self.agent/"conf/ca.pem"),"ca_sha256":"0"*64,"release_public_key_file":str(self.agent/"conf/public.pem")}
        self.private(self.agent/"conf/agent.yaml",json.dumps(cfg).encode())
        bindings=[]
        for component,version in [("agent","2.0.0"),("openresty","1.0.0"),("filebeat","1.0.0")]:
            data=("TEST_ONLY_"+component).encode();digest=hashlib.sha256(data).hexdigest()
            bindings.append({"component":component,"version":version,"name":component,"size":len(data),"sha256":digest})
            self.private(self.agent/"install/artifacts"/digest,data)
        self.private(self.agent/"install/components.json",json.dumps(bindings).encode())
        args=argparse.Namespace(repair=True,token_file=None,master=None,main_ip=None,ca_file=None,ca_sha256=None,release_public_key=None)
        assets={name:"TEST_ONLY_DEPLOYMENT" for name in ("cdn-agent.service","cdn-edge.service","cdn-filebeat.service","uninstall.sh","cdn-go.logrotate")}
        with patch.object(n,"ASSETS",assets),patch.object(n,"verify_binding") as verify,patch.object(n,"Channel",return_value=Mock(bindings=lambda: bindings,get=Mock(side_effect=AssertionError("cached repair must not download artifacts")))),patch.object(n.Installation,"restore_cached") as restore,contextlib.redirect_stdout(io.StringIO()) as printed:
            n.Installation().install(args)
            self.assertEqual(verify.call_count,3);restore.assert_called_once()
        self.assertEqual((identity.read_bytes(),credential.read_bytes()),before)
        current=n.normalized(n.read_json(self.manifest)["bindings"])
        self.assertEqual(next(b["version"] for b in current if b["component"]=="agent"),"2.0.0")
        self.assertEqual(next(b["version"] for b in current if b["component"]=="filebeat"),"1.0.0")
        return printed.getvalue()

    def test_M310_U049_bound_filebeat_registry_is_selective(self):
        data=self.beat/"data";self.install.mkdir(data)
        identity="11111111-2222-4333-8444-555555555555"
        self.private(data/"meta.json",json.dumps({"uuid":identity}).encode())
        self.private(data/"registry/filebeat/meta.json",b'{"version":"1"}')
        self.private(data/"registry/filebeat/log.json",b'{"op":"set","id":1}\n{"k":"filestream::TEST_ONLY","v":{}}\n')
        checkpoint=self.private(data/"registry/filebeat/123.json",b'{"_key":"filestream::TEST_ONLY","offset":42}\n')
        pointer=self.private(data/"registry/filebeat/active.dat",str(checkpoint).encode())
        foreign=self.private(data/"registry/filebeat/foreign.json",b"TEST_ONLY_FOREIGN")
        self.failure("NODE_FILEBEAT_IDENTITY_UNCONFIRMED",n.adopt_filebeat_registry,self.install)
        self.install.journal["filebeat_uuid"]=identity;self.install.save()
        n.adopt_filebeat_registry(self.install)
        self.assertIn(str(data/"registry/filebeat/log.json"),self.install.journal["files"])
        self.assertNotIn(str(foreign),self.install.journal["files"])
        self.assertTrue(foreign.exists())
        self.private(pointer,b"/other-product/123.json")
        self.failure("NODE_FILEBEAT_REGISTRY_INVALID",n.adopt_filebeat_registry,self.install)

    def test_M310_U049_network_ownership_partial_failure_and_no_flush(self):
        owner=self.install.journal["owner"]
        name="cdn_go_"+owner.replace("-","")[:12]+"_test"
        owned={"tool":"iptables","owner":owner,"delete":["-t","filter","-D","INPUT","-m","comment","--comment","cdn-go:"+owner,"-j","DROP"]}
        foreign={"tool":"iptables","owner":"OTHER_PRODUCT","delete":["-F"]}
        self.install.journal["network"]={"firewall":[owned,foreign],"ipsets":[{"name":name,"owner":owner}]}
        calls=[]
        def run(args,env=None):
            calls.append(args)
            if args==["ipset","list","-name"]:return (name+"\nOTHER_PRODUCT_SET\n").encode()
            return b""
        with patch.object(n,"run",run),patch.object(n,"command_status",side_effect=lambda args:(calls.append(args) or 0)):
            errors=[];n.remove_network(self.install,errors)
        self.assertEqual(len(errors),1)
        self.assertEqual(self.install.journal["network"]["firewall"],[foreign])
        self.assertEqual(self.install.journal["network"]["ipsets"],[])
        self.assertIn(["ipset","destroy",name],calls)
        self.assertFalse(any("-F" in args or "OTHER_PRODUCT_SET" in args for args in calls))

    def test_M310_U053_actual_filesystem_probe_isolated_and_cleans_up(self):
        # Short Unix socket path on both Darwin and Linux; the production probe
        # runs inside its protected canonical install directory.
        with tempfile.TemporaryDirectory(prefix="m310-fs-",dir="/private/tmp" if Path("/private/tmp").exists() else "/tmp") as directory:
            root=Path(directory).resolve()
            with patch.object(n,"safe_path",lambda value:Path(value)):
                n.filesystem_capabilities(root)
            self.assertEqual(list(root.iterdir()),[])

    def test_M310_first_install_persists_binding_before_identity_and_keeps_token_out_of_arguments(self):
        token="A"*43;ca=self.private(self.root/"offline-ca.pem",b"TEST_ONLY_CA");public=self.private(self.root/"offline-release.pem",b"TEST_ONLY_PUBLIC")
        bindings=[]
        for component in ("agent","openresty","filebeat"):
            data=("TEST_ONLY_"+component).encode();digest=hashlib.sha256(data).hexdigest()
            bindings.append({"component":component,"version":"1.0.0","name":component,"size":len(data),"sha256":digest})
            self.private(self.agent/"install/artifacts"/digest,data)
        registered=False;calls=[]
        def run(args,env=None):
            nonlocal registered
            self.assertFalse(any(token in arg for arg in args))
            calls.append(args)
            if args[0]=="systemctl" and "show" in args:return b"not-found\n"
            if "--prepare-only" in args:
                self.assertEqual(env["CDN_AGENT_INSTALL_TOKEN"],token)
                self.assertTrue((self.agent/"install/components.json").exists())
                self.private(self.agent/"state/identity.json",b'{"node_id":"0","installation_id":"TEST_ONLY_ORIGINAL","pending_ciphertext":"TEST_ONLY_ENCRYPTED"}')
                self.private(self.agent/"conf/credential",b"T"*32)
            if "--register-only" in args:
                identity=json.loads((self.agent/"state/identity.json").read_text());identity["node_id"]="7";identity.pop("pending_ciphertext")
                self.private(self.agent/"state/identity.json",json.dumps(identity).encode());registered=True
            if args[:2]==["systemctl","start"]:self.assertTrue(registered)
            return b""
        args=argparse.Namespace(repair=False,master="https://test.invalid",main_ip="192.0.2.31",ca_file=ca,ca_sha256="0"*64,release_public_key=public,_token=token)
        assets={name:"TEST_ONLY_DEPLOYMENT" for name in ("cdn-agent.service","cdn-edge.service","cdn-filebeat.service","uninstall.sh","cdn-go.logrotate")}
        with patch.object(n,"ASSETS",assets),patch.object(n,"run",run),patch.object(n,"verify_binding"),patch.object(n,"Channel",return_value=Mock(bindings=lambda:bindings)),patch.object(n.Installation,"restore_cached"),contextlib.redirect_stdout(io.StringIO()) as output:
            n.Installation().install(args)
        self.assertTrue(registered);self.assertEqual(args._token,"");self.assertNotIn(token,output.getvalue())
        self.assertEqual(n.read_json(self.manifest)["phase"],"INSTALLED")
        for path in self.agent.rglob("*"):
            if path.is_file():self.assertNotIn(token.encode(),path.read_bytes())

    def test_M310_bootstrap_environment_removed_before_preflight_children(self):
        def preflight(repair):
            self.assertNotIn("CDN_AGENT_INSTALL_TOKEN",os.environ)
            n.fail("TEST_ONLY_PREFLIGHT_STOP")
        with patch.dict(os.environ,{"CDN_AGENT_INSTALL_TOKEN":"A"*43}),patch.object(n.sys,"argv",["install.sh","--repair"]),patch.object(n,"preflight",preflight):
            self.failure("TEST_ONLY_PREFLIGHT_STOP",n.main)

    def test_M310_service_stop_failure_still_attempts_other_units(self):
        for name in ("cdn-agent.service","cdn-filebeat.service","cdn-edge.service"):
            self.install.write(n.UNITS/name,b"TEST_ONLY_UNIT")
        calls=[]
        def run(args,env=None):
            calls.append(args)
            if args==["systemctl","stop","cdn-agent.service"]:n.fail("TEST_ONLY_STOP_FAILURE")
            return b""
        with patch.object(n,"run",run),contextlib.redirect_stdout(io.StringIO()),contextlib.redirect_stderr(io.StringIO()):
            self.failure("NODE_UNINSTALL_PARTIAL",n.uninstall)
        for name in ("cdn-agent.service","cdn-filebeat.service","cdn-edge.service"):
            self.assertIn(["systemctl","stop",name],calls)
        self.assertEqual(n.read_json(self.manifest)["phase"],"UNINSTALL_PARTIAL")

    def test_M310_U050_lost_confirmation_replays_before_missing_shipper_download(self):
        identity=self.agent/"state/identity.json"
        original={"node_id":"0","installation_id":"TEST_ONLY_ORIGINAL","pending_ciphertext":"TEST_ONLY_SEALED_TOKEN"}
        self.private(identity,json.dumps(original).encode())
        self.private(self.agent/"conf/credential",b"T"*32)
        cfg={"master_url":"https://test.invalid","ca_file":str(self.agent/"conf/ca.pem"),"ca_sha256":"0"*64,"release_public_key_file":str(self.agent/"conf/public.pem"),"openresty_binary":str(self.edge/"runtime/nginx/sbin/nginx")}
        self.private(self.agent/"conf/agent.yaml",json.dumps(cfg).encode())
        bindings=[];bodies={}
        for component in ("agent","openresty","filebeat"):
            body=("TEST_ONLY_"+component).encode();digest=hashlib.sha256(body).hexdigest();bodies[component]=body
            bindings.append({"component":component,"version":"1.0.0","name":component,"size":len(body),"sha256":digest,"signature":"TEST_ONLY_SIGNATURE"})
            if component!="filebeat":self.private(self.agent/"install/artifacts"/digest,body)
        self.private(self.agent/"install/components.json",json.dumps(bindings).encode())
        self.install.write(self.agent/"bin/cdn-agent",bodies["agent"])
        self.install.write(Path(cfg["openresty_binary"]),b"TEST_ONLY_VERIFIED_RUNTIME")
        self.install.journal["bindings"]=bindings;self.install.save()
        calls=[]
        def run(args,env=None):
            if "--register-only" in args:
                calls.append("exact-registration")
                self.assertEqual(json.loads(identity.read_text())["installation_id"],original["installation_id"])
                saved=dict(original,node_id="7");saved.pop("pending_ciphertext")
                self.private(identity,json.dumps(saved).encode())
            return b""
        class Response(io.BytesIO):pass
        def get(path,offset):
            calls.append("HMAC-artifact")
            response=Response(bodies["filebeat"]);response.status=200;response.headers={"X-Release-Signature":"TEST_ONLY_SIGNATURE"};return response
        channel=Mock(bindings=lambda:bindings,get=get)
        assets={name:"TEST_ONLY_DEPLOYMENT" for name in ("cdn-agent.service","cdn-edge.service","cdn-filebeat.service","uninstall.sh","cdn-go.logrotate")}
        args=argparse.Namespace(repair=True,token_file=None,master=None,main_ip=None,ca_file=None,ca_sha256=None,release_public_key=None)
        with patch.object(n,"ASSETS",assets),patch.object(n,"run",run),patch.object(n,"verify_binding"),patch.object(n,"Channel",return_value=channel) as transport,patch.object(n.Installation,"restore_cached") as restore,contextlib.redirect_stdout(io.StringIO()):
            n.Installation().install(args)
            restore.assert_called_once()
            self.assertNotIn("token",transport.call_args.kwargs)
        self.assertLess(calls.index("exact-registration"),calls.index("HMAC-artifact"))
        self.assertEqual(json.loads(identity.read_text())["installation_id"],original["installation_id"])

    def test_R_NODE_08_rotate_release_key_changes_signatures_only(self):
        self.private(self.agent/"state/identity.json",json.dumps({"node_id":"7"}).encode())
        self.private(self.agent/"conf/credential",b"T"*32)
        cfg={"master_url":"https://test.invalid","ca_file":str(self.agent/"conf/ca.pem"),"ca_sha256":"0"*64}
        self.private(self.agent/"conf/agent.yaml",json.dumps(cfg).encode())
        old=[{"component":c,"version":"1.0.0","name":c,"size":1,"sha256":"a"*64,"signature":"OLD"} for c in ("agent","openresty","filebeat")]
        self.install.write(self.agent/"install/components.json",json.dumps(old).encode(),True)
        self.install.write(self.agent/"conf/release-public.pem",b"TEST_ONLY_OLD_KEY",True)
        new_key=self.private(self.root/"new.pem",b"TEST_ONLY_NEW_KEY")
        new=[dict(row,signature="NEW") for row in old]
        def signed_by_new(binding,public):
            if binding["signature"]!="NEW": n.fail("NODE_SIGNATURE_INVALID")
        def rotate(rows):
            with patch.object(n,"Channel",return_value=Mock(bindings=lambda:rows)),patch.object(n,"verify_binding",signed_by_new),contextlib.redirect_stdout(io.StringIO()):
                n.Installation().rotate_release_key(str(new_key))
        public=self.agent/"conf/release-public.pem"
        self.failure("NODE_RELEASE_KEY_MISMATCH",rotate,old)
        self.failure("NODE_ROTATE_BINDING_CONFLICT",rotate,[dict(new[0],version="2.0.0"),*new[1:]])
        self.assertEqual(public.read_bytes(),b"TEST_ONLY_OLD_KEY")
        self.assertNotIn("restart",str(self.commands))
        rotate(new)
        self.assertEqual(public.read_bytes(),b"TEST_ONLY_NEW_KEY")
        self.assertEqual({row["signature"] for row in json.loads((self.agent/"install/components.json").read_text())},{"NEW"})
        self.assertIn(["systemctl","restart","cdn-agent.service"],self.commands)

    def test_M310_actual_master_detection_refuses_binary_and_loaded_unit(self):
        program=self.private(self.base/"bin/cdn-master")
        self.failure("NODE_MASTER_INSTALLED",REAL_MASTER_GUARD)
        program.unlink()
        with patch.object(n,"run",return_value=b"loaded\n"):
            self.failure("NODE_MASTER_INSTALLED",REAL_MASTER_GUARD)
        REAL_MASTER_GUARD()

    def test_M310_master_guard_blocks_before_uninstall(self):
        with patch.object(n,"master_guard",side_effect=n.Failure("NODE_MASTER_INSTALLED")):
            self.failure("NODE_MASTER_INSTALLED",n.uninstall,True)
        self.assertTrue(self.manifest.exists())

    def test_M310_archive_rejects_traversal_link_escape_devices_and_duplicates(self):
        for name,link,kind in [("../escape",None,None),("safe","../../escape",None),("device",None,tarfile.CHRTYPE)]:
            with self.subTest(name=name):
                archive=self.root/"archive.tar.gz"
                with tarfile.open(archive,"w:gz") as out:
                    item=tarfile.TarInfo(name)
                    if link:item.type=tarfile.SYMTYPE;item.linkname=link
                    if kind:item.type=kind
                    out.addfile(item)
                with self.assertRaises(n.Failure):n.extract(archive,self.root/"output")
        self.assertFalse((self.root.parent/"escape").exists())

    def test_M310_real_TLS_pin_node_HMAC_and_redirect_rejection(self):
        cert=self.root/"ca.pem";key=self.root/"key.pem"
        result=subprocess.run(["openssl","req","-x509","-newkey","ed25519","-nodes","-keyout",str(key),"-out",str(cert),"-days","1","-subj","/CN=TEST_ONLY_M310","-addext","subjectAltName=IP:127.0.0.1"],stdout=subprocess.PIPE,stderr=subprocess.PIPE)
        self.assertEqual(result.returncode,0);cert.chmod(0o600);key.chmod(0o600)
        observed=[]
        class Handler(BaseHTTPRequestHandler):
            def log_message(self,*args):pass
            def do_GET(self):
                observed.append((self.path,dict(self.headers)))
                if self.path=="/redirect":
                    self.send_response(302);self.send_header("Location","/other");self.end_headers();return
                self.send_response(200);self.end_headers()
                self.wfile.write(b'{"upgrade_pending":true}' if self.path=="/agent/v1/installation" else b"TEST_ONLY_TLS_BODY")
        server=ThreadingHTTPServer(("127.0.0.1",0),Handler)
        context=ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER);context.load_cert_chain(cert,key);server.socket=context.wrap_socket(server.socket,server_side=True)
        thread=threading.Thread(target=server.serve_forever,daemon=True);thread.start()
        self.addCleanup(lambda:(server.shutdown(),server.server_close(),thread.join()))
        fingerprint=hashlib.sha256(ssl.PEM_cert_to_DER_cert(cert.read_text())).hexdigest()
        url="https://127.0.0.1:"+str(server.server_port)
        self.failure("NODE_CA_FINGERPRINT_MISMATCH",n.Channel,url,cert,"0"*64,token="A"*43)
        channel=n.Channel(url,cert,fingerprint,token="A"*43)
        with channel.get("/artifact") as response:self.assertEqual(response.read(),b"TEST_ONLY_TLS_BODY")
        self.assertEqual(observed[-1][1]["Authorization"],"Bearer "+"A"*43)
        self.failure("NODE_REDIRECT_REJECTED",channel.get,"/redirect")
        channel=n.Channel(url,cert,fingerprint,identity={"node_id":"7"},credential=b"T"*32)
        with channel.get("/node") as response:response.read()
        headers=observed[-1][1]
        message="\n".join(["GET","/node",headers["X-Timestamp"],headers["X-Nonce"],hashlib.sha256(b"").hexdigest()])
        self.assertEqual(headers["X-Signature"],hmac.new(b"T"*32,message.encode(),hashlib.sha256).hexdigest())
        self.assertNotIn("Authorization",headers)
        self.failure("NODE_REPAIR_UPGRADE_PENDING",channel.bindings)

    def test_M310_bound_download_resumes_and_rejects_corrupt_bytes(self):
        content=b"TEST_ONLY_ARTIFACT_CONTENT";digest=hashlib.sha256(content).hexdigest()
        binding={"name":"test-agent","component":"agent","version":"1.0.0","size":len(content),"sha256":digest,"signature":"TEST_ONLY_SIGNATURE"}
        cache=self.root/"cache";cache.mkdir(mode=0o700);partial=cache/(digest+".partial");self.private(partial,content[:5])
        class Response(io.BytesIO):pass
        calls=[]
        class Channel:
            def get(self,path,offset):
                calls.append((path,offset));response=Response(content[offset:]);response.status=206;response.headers={"X-Release-Signature":"TEST_ONLY_SIGNATURE","Content-Range":f"bytes {offset}-{len(content)-1}/{len(content)}"};return response
        with patch.object(n,"verify_binding"):
            path=n.fetch(Channel(),binding,cache,self.root/"public.pem")
            self.assertEqual(path.read_bytes(),content);self.assertEqual(calls[0][1],5)
            path.unlink();self.private(partial,b"WRONG")
            self.failure("NODE_DOWNLOAD_DIGEST_INVALID",n.fetch,Channel(),binding,cache,self.root/"public.pem")
            self.assertFalse(partial.exists())

    def test_M310_signature_and_digest_use_real_ed25519_verification(self):
        # Replace the command fixture for this test only; all keys are disposable.
        def real(args,env=None):
            r=subprocess.run(args,stdout=subprocess.PIPE,stderr=subprocess.PIPE,env=env,check=False)
            if r.returncode:n.fail("NODE_COMMAND_FAILED")
            return r.stdout
        with patch.object(n,"run",real):
            key=self.root/"key";public=self.root/"public"
            real(["openssl","genpkey","-algorithm","ED25519","-out",str(key)])
            real(["openssl","pkey","-in",str(key),"-pubout","-out",str(public)])
            content=b"TEST_ONLY_ARTIFACT"
            manifest={"schema":"v1","version":"1.0.0","channel":"stable","published_at":"2026-10-24T00:00:00Z","minimum_upgrade_version":"0.0.0","files":[{"name":"test-agent","size":len(content),"sha256":hashlib.sha256(content).hexdigest()}]}
            raw=json.dumps(manifest,separators=(",",":"),sort_keys=True).encode()
            (self.root/"message").write_bytes(b"cdn-go-release-manifest-v1\n"+raw)
            real(["openssl","pkeyutl","-sign","-inkey",str(key),"-rawin","-in",str(self.root/"message"),"-out",str(self.root/"sig")])
            binding=dict(manifest["files"][0],component="agent",version="1.0.0",manifest_sha256=hashlib.sha256(raw).hexdigest(),manifest=base64.b64encode(raw).decode(),signature=base64.urlsafe_b64encode((self.root/"sig").read_bytes()).decode().rstrip("="))
            n.verify_binding(binding,public)
            for field,value in [("sha256","0"*64),("manifest_sha256","0"*64),("signature",base64.urlsafe_b64encode(b"0"*64).decode().rstrip("="))]:
                bad=dict(binding);bad[field]=value
                with self.assertRaises(n.Failure):n.verify_binding(bad,public)

if __name__=="__main__":unittest.main()
