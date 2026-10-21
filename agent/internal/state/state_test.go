package state

import (
	"bytes"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func template() *pb.RegisterRequest {
	return &pb.RegisterRequest{InstallToken: strings.Repeat("A", 43), MainIp: "192.0.2.30", Hostname: "TEST-ONLY-agent", Ips: []string{"10.0.0.2"}, Os: "linux", Arch: "amd64", AgentVersion: "TEST ONLY", OpenrestyVersion: "TEST ONLY", SupportedSchemaVersions: []uint32{1}}
}
func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func TestM302DurableIdentityBeforeNetworkAndRestart_R_AGENT_01(t *testing.T) {
	root := filepath.Join(t.TempDir(), "agent")
	store, err := Open(root)
	check(t, err)
	request := template()
	identity, pending, err := store.Prepare(request, false)
	check(t, err)
	if identity.NodeID != 0 || pending == nil || pending.InstallationId == "" || pending.RegistrationRequestId == "" {
		t.Fatal("pending identity was not completed")
	}
	firstCredential := append([]byte{}, pending.Credential...)
	defer clear(firstCredential)
	for _, name := range []string{"state/identity.json", "state/local-key.json", "conf/credential"} {
		info, err := os.Stat(filepath.Join(root, name))
		check(t, err)
		if info.Mode().Perm() != 0600 {
			t.Fatal("private file permissions differ")
		}
	}
	raw, err := os.ReadFile(filepath.Join(root, "state/identity.json"))
	check(t, err)
	if bytes.Contains(raw, []byte(request.InstallToken)) || bytes.Contains(raw, firstCredential) {
		t.Fatal("pending secrets must be encrypted")
	}
	_, err = Open(root)
	if err == nil {
		t.Fatal("concurrent process acquired the identity lock")
	}
	check(t, store.Close())
	store, err = Open(root)
	check(t, err)
	defer func() { check(t, store.Close()) }()
	retry := template()
	retry.InstallToken = ""
	again, restored, err := store.Prepare(retry, false)
	check(t, err)
	if again.InstallationID != identity.InstallationID || again.RequestID != identity.RequestID || !bytes.Equal(restored.Credential, firstCredential) || restored.InstallToken != strings.Repeat("A", 43) {
		t.Fatal("restart changed the original registration")
	}
	different := template()
	different.InstallToken = strings.Repeat("B", 43)
	if _, _, err = store.Prepare(different, false); err == nil {
		t.Fatal("pending identity accepted a replacement token")
	}
	changedIP := template()
	changedIP.MainIp = "10.1.2.3"
	if _, _, err = store.Prepare(changedIP, false); err == nil {
		t.Fatal("pending identity silently changed its address")
	}
	check(t, store.Registered(again, &pb.RegisterResponse{NodeId: 9007199254740993, HeartbeatIntervalSeconds: 15, ConfigSigningPublicKey: bytes.Repeat([]byte{0x54}, 32)}))
	registered, err := store.Load()
	check(t, err)
	if registered.NodeID != 9007199254740993 || registered.PendingCiphertext != "" {
		t.Fatal("registration did not remove the pending token")
	}
	retry.InstallToken = ""
	same, pending, err := store.Prepare(retry, true)
	check(t, err)
	if pending != nil || same.NodeID != registered.NodeID {
		t.Fatal("repair created a fresh registration")
	}
	if _, _, err = store.Prepare(template(), true); err == nil {
		t.Fatal("repair accepted a new token")
	}
	if _, _, err = store.Prepare(template(), false); err == nil {
		t.Fatal("registered state accepted a fresh installation")
	}
}
func TestM302CorruptOrMissingStateNeverRegeneratesIdentity_R_AGENT_03(t *testing.T) {
	for _, scenario := range []string{"key-missing", "credential-link", "identity-corrupt", "aad-mismatch", "broad-key"} {
		t.Run(scenario, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "agent")
			store, err := Open(root)
			check(t, err)
			defer func() { check(t, store.Close()) }()
			identity, _, err := store.Prepare(template(), false)
			check(t, err)
			switch scenario {
			case "key-missing":
				check(t, os.Remove(filepath.Join(root, "state/local-key.json")))
			case "credential-link":
				path := filepath.Join(root, "conf/credential")
				check(t, os.Rename(path, path+".saved"))
				check(t, os.Symlink(path+".saved", path))
			case "identity-corrupt":
				check(t, AtomicWrite(filepath.Join(root, "state/identity.json"), []byte(`{`)))
			case "aad-mismatch":
				identity.InstallationID = "00000000-0000-4000-8000-000000000001"
				check(t, store.Save(identity))
			case "broad-key":
				check(t, os.Chmod(filepath.Join(root, "state/local-key.json"), 0644))
			}
			if _, _, err = store.Prepare(template(), false); err == nil {
				t.Fatal("damaged state was replaced with a fresh identity")
			}
		})
	}
	store, err := Open(filepath.Join(t.TempDir(), "agent"))
	check(t, err)
	defer func() { check(t, store.Close()) }()
	if _, _, err = store.Prepare(template(), true); err == nil {
		t.Fatal("repair created missing state")
	}
}
func TestM302TaskResultEncryptedAcrossRestart(t *testing.T) {
	root := filepath.Join(t.TempDir(), "agent")
	store, err := Open(root)
	check(t, err)
	_, _, err = store.Prepare(template(), false)
	check(t, err)
	result := &pb.TaskResultRequest{Id: 9007199254740993, LeaseRevision: 3, ErrorCode: "UNSUPPORTED_TASK", Result: []byte("TEST ONLY private result")}
	check(t, store.SaveResult(result))
	raw, err := os.ReadFile(filepath.Join(root, "state/task-result"))
	check(t, err)
	if bytes.Contains(raw, result.Result) {
		t.Fatal("plaintext result persisted")
	}
	check(t, store.Close())
	store, err = Open(root)
	check(t, err)
	defer func() { check(t, store.Close()) }()
	retry := template()
	retry.InstallToken = ""
	_, _, err = store.Prepare(retry, false)
	check(t, err)
	pending, err := store.PendingResult()
	check(t, err)
	if pending == nil || pending.Id != result.Id || pending.LeaseRevision != result.LeaseRevision || !bytes.Equal(pending.Result, result.Result) {
		t.Fatal("result did not survive restart")
	}
	check(t, store.ClearResult())
	pending, err = store.PendingResult()
	check(t, err)
	if pending != nil {
		t.Fatal("acknowledged result remained pending")
	}
}
func TestM302AtomicWriteRejectsLinksAndKeepsOldFileOnFailure(t *testing.T) {
	root := filepath.Join(t.TempDir(), "agent")
	path := filepath.Join(root, "state.json")
	check(t, AtomicWrite(path, []byte(`{"TEST ONLY":1}`)))
	check(t, os.Symlink(path, filepath.Join(root, "link")))
	if err := AtomicWrite(filepath.Join(root, "link"), []byte("bad")); err == nil {
		t.Fatal("followed a state symlink")
	}
	raw, err := os.ReadFile(path)
	check(t, err)
	if !json.Valid(raw) {
		t.Fatal("old state changed after rejected write")
	}
}
