package tasks

import (
	"cdn-go/agent/internal/client"
	"cdn-go/agent/internal/state"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestM302UnsupportedActionsAndDurableResultRetry(t *testing.T) {
	store, err := state.Open(filepath.Join(t.TempDir(), "agent"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	}()
	_, _, err = store.Prepare(&pb.RegisterRequest{InstallToken: strings.Repeat("A", 43), MainIp: "192.0.2.30", Hostname: "TEST-ONLY", Os: "linux", Arch: "amd64", AgentVersion: "TEST ONLY", OpenrestyVersion: "TEST ONLY", SupportedSchemaVersions: []uint32{1}}, false)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	c := &client.Client{BaseURL: server.URL, HTTP: server.Client(), NodeID: 1, Credential: []byte(strings.Repeat("T", 32)), Now: time.Now}
	result := Execute(&pb.NodeTask{Id: 1, LeaseRevision: 3, Type: "FUTURE_UNKNOWN"})
	if result.Success || result.ErrorCode != "UNSUPPORTED_TASK" {
		t.Fatal("unsupported action falsely succeeded")
	}
	if err = Handle(t.Context(), store, c, &pb.NodeTask{Id: 1, LeaseRevision: 3, Type: "UPGRADE_EDGE"}); err == nil {
		t.Fatal("failed result post was lost")
	}
	pending, err := store.PendingResult()
	if err != nil || pending == nil {
		t.Fatal("result was not retained")
	}
	if err = Flush(t.Context(), store, c); err != nil {
		t.Fatal(err)
	}
	pending, err = store.PendingResult()
	if err != nil || pending != nil {
		t.Fatal("result was not acknowledged")
	}
}
