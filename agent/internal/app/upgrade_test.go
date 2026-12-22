package app

import (
	"cdn-go/agent/internal/client"
	"cdn-go/agent/internal/config"
	"cdn-go/agent/internal/state"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/agentproto"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// R-NODE-07: a node that cannot prepare an upgrade says so; the master must not be
// left waiting for the task lease to lapse.
func TestM308UpgradePrepareFailureIsReported(t *testing.T) {
	var sent pb.TaskResultRequest
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err == nil {
			err = agentproto.Decode(raw, &sent)
		}
		if err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	root := t.TempDir()
	// The state directory must be private; TempDir follows the umask.
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := state.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	// Creates the local key that seals the pending result; the empty registration itself is refused.
	_, _, _ = store.Prepare(&pb.RegisterRequest{}, false)
	c := &client.Client{HTTP: server.Client(), BaseURL: server.URL, NodeID: 7, Credential: []byte(strings.Repeat("T", 32)), Now: time.Now}
	a := &App{Config: config.Config{Root: root}, Version: "1.9.0"}
	if err = a.upgradeTask(t.Context(), store, c, &pb.NodeTask{Id: 3, LeaseRevision: 1}); err != nil {
		t.Fatal(err)
	}
	if sent.Id != 3 || sent.Success || !slices.Contains(agentproto.ResultCodes, sent.ErrorCode) {
		t.Fatal(sent.Id, sent.ErrorCode)
	}
}
