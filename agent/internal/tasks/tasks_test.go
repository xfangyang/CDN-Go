package tasks

import (
	"cdn-go/agent/internal/client"
	"cdn-go/agent/internal/state"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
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

// R-CERT-03: the executor writes the HTTP-01 response, then removes it.
func TestRCERT03ExecutorACMEToken(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "acme")
	x := &Executor{ACMEDir: dir}
	token := "abcdefghijklmnop_0123"
	present := x.Run(context.Background(), &pb.NodeTask{Id: 1, Type: "ACME_HTTP_TOKEN", Payload: []byte(`{"token":"` + token + `","key_authorization":"` + token + `.thumbprint_0123456789"}`)})
	if !present.Success {
		t.Fatalf("present failed: %v", present.ErrorCode)
	}
	if _, err := os.Stat(filepath.Join(dir, token)); err != nil {
		t.Fatal(err)
	}
	remove := x.Run(context.Background(), &pb.NodeTask{Id: 2, Type: "ACME_HTTP_TOKEN", Payload: []byte(`{"token":"` + token + `","remove":true}`)})
	if !remove.Success {
		t.Fatalf("remove failed: %v", remove.ErrorCode)
	}
	if bad := x.Run(context.Background(), &pb.NodeTask{Id: 3, Type: "ACME_HTTP_TOKEN", Payload: []byte(`{"token":"x"}`)}); bad.Success {
		t.Fatal("invalid token accepted")
	}
}

type unbanRecorder struct {
	lifted []string
	err    error
}

func (u *unbanRecorder) Unban(_ context.Context, site, ip string) error {
	u.lifted = append(u.lifted, site+"/"+ip)
	return u.err
}

func TestM707UnblockTasksLiftTheListedBans(t *testing.T) { // §9.12 解封任务
	node := &unbanRecorder{}
	x := &Executor{Node: node}
	for _, kind := range []string{"UNBLOCK_IP", "UNBLOCK_SITE"} {
		result := x.Run(context.Background(), &pb.NodeTask{Id: 5, LeaseRevision: 2, Type: kind, Payload: []byte(`{"site_id":7,"ips":["203.0.113.9"]}`)})
		if !result.Success || result.LeaseRevision != 2 {
			t.Fatalf("%s: %+v", kind, result)
		}
	}
	if len(node.lifted) != 2 || node.lifted[0] != "7/203.0.113.9" {
		t.Fatalf("lifted %v", node.lifted)
	}
	if bad := x.Run(context.Background(), &pb.NodeTask{Id: 6, Type: "UNBLOCK_IP", Payload: []byte(`{"site_id":7}`)}); bad.Success {
		t.Fatal("a task without addresses must fail")
	}
	node.err = context.DeadlineExceeded
	if failed := x.Run(context.Background(), &pb.NodeTask{Id: 7, Type: "UNBLOCK_IP", Payload: []byte(`{"site_id":7,"ips":["203.0.113.9"]}`)}); failed.Success || failed.ErrorCode != "TASK_EXECUTION_FAILED" {
		t.Fatalf("%+v", failed)
	}
	if none := (&Executor{}).Run(context.Background(), &pb.NodeTask{Id: 8, Type: "UNBLOCK_IP", Payload: []byte(`{"site_id":7,"ips":["203.0.113.9"]}`)}); none.Success {
		t.Fatal("no firewall table, no success")
	}
}
