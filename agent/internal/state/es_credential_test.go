package state

import (
	"bytes"
	"encoding/pem"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
)

func TestM307ESCredentialEncryptedBoundAndMonotonicAcrossRestart(t *testing.T) {
	server := httptest.NewTLSServer(nil)
	defer server.Close()
	root := filepath.Join(t.TempDir(), "agent")
	store, e := Open(root)
	check(t, e)
	identity, _, e := store.Prepare(template(), false)
	check(t, e)
	check(t, store.Registered(identity, &pb.RegisterResponse{NodeId: 77, HeartbeatIntervalSeconds: 15, ConfigSigningPublicKey: bytes.Repeat([]byte{0x54}, 32)}))
	value := &pb.ESCredentialResponse{Url: server.URL, CaPem: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), KeyId: "TEST_ONLY_KEY_ID", ApiKey: "TEST_ONLY_PRIVATE_API_KEY", Generation: 1}
	check(t, store.SaveESCredential(value))
	path := filepath.Join(root, "state/es-credential")
	raw, e := os.ReadFile(path)
	check(t, e)
	if bytes.Contains(raw, []byte(value.ApiKey)) {
		t.Fatal("persisted plaintext ES API key")
	}
	info, e := os.Stat(path)
	check(t, e)
	if info.Mode().Perm() != 0600 {
		t.Fatal("secret file must be 0600")
	}
	check(t, store.Close())
	store, e = Open(root)
	check(t, e)
	defer func() { check(t, store.Close()) }()
	retry := template()
	retry.InstallToken = ""
	_, _, e = store.Prepare(retry, true)
	check(t, e)
	restored, e := store.ESCredential()
	check(t, e)
	if restored.ApiKey != value.ApiKey || restored.KeyId != value.KeyId || restored.Generation != 1 {
		t.Fatal("key changed on restart")
	}
	value.ApiKey = "TEST_ONLY_NEW_KEY"
	if store.SaveESCredential(value) == nil {
		t.Fatal("same generation accepted replacement secret")
	}
	value.Generation = 2
	check(t, store.SaveESCredential(value))
	value.Generation = 1
	if store.SaveESCredential(value) == nil {
		t.Fatal("stale generation restored revoked key")
	}
	identity.NodeID++
	check(t, store.Save(identity))
	if _, e = store.ESCredential(); e == nil {
		t.Fatal("transplanted ciphertext accepted")
	}
}

func TestM307ESCredentialRejectsUnsafeEndpointAndDamagedState(t *testing.T) {
	server := httptest.NewTLSServer(nil)
	defer server.Close()
	store, e := Open(filepath.Join(t.TempDir(), "agent"))
	check(t, e)
	defer func() { check(t, store.Close()) }()
	identity, _, e := store.Prepare(template(), false)
	check(t, e)
	check(t, store.Registered(identity, &pb.RegisterResponse{NodeId: 7, HeartbeatIntervalSeconds: 15, ConfigSigningPublicKey: bytes.Repeat([]byte{0x54}, 32)}))
	for _, endpoint := range []string{"http://127.0.0.1", "https://TEST_ONLY:SECRET@localhost", "https://localhost/path", "https://localhost/?key=TEST_ONLY"} {
		if store.SaveESCredential(&pb.ESCredentialResponse{Url: endpoint, CaPem: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), KeyId: "TEST_ONLY_ID", ApiKey: "TEST_ONLY_KEY", Generation: 1}) == nil {
			t.Fatal("accepted unsafe ES endpoint")
		}
	}
	check(t, AtomicWrite(filepath.Join(store.Root, "state/es-credential"), []byte("TEST_ONLY_DAMAGED_CIPHERTEXT")))
	if _, e = store.ESCredential(); e == nil {
		t.Fatal("damaged credential silently discarded")
	}
}
