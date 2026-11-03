package state

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/monitor/service/v1"
	"cdn-go/pkg/monitorproto"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func root(t *testing.T) string {
	t.Helper()
	p, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	return filepath.Join(p, "monitor")
}
func runtimeParameters() *pb.RuntimeParameters {
	return &pb.RuntimeParameters{HeartbeatIntervalSeconds: 10, PollIntervalSeconds: 2, RequestTimeoutMs: 1000, Concurrency: 2}
}
func template() *pb.RegisterRequest {
	return &pb.RegisterRequest{InstallToken: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0xFA}, 32)), Hostname: "FAKE_HOST", Os: "linux", Arch: "amd64", MonitorVersion: "v-test", Capabilities: []string{"probe.ping.v1"}}
}

// U-064/§10.12: stable request/credential survives registration response loss; repair cannot replace it.
func TestM405StableRegistrationRepairAndPermissions(t *testing.T) {
	p := root(t)
	s, e := Open(p)
	if e != nil {
		t.Fatal(e)
	}
	q, e := s.Prepare("https://master.invalid", "FAKE_CA", runtimeParameters(), template(), false)
	if e != nil {
		t.Fatal(e)
	}
	original := proto.Clone(q).(*pb.RegisterRequest)
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(filepath.Join(p, "state", "identity.json"))
	if e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(raw, []byte(q.InstallToken)) || bytes.Contains(raw, q.Credential) {
		t.Fatal("plaintext secret in journal")
	}
	s, e = Open(p)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	q, e = s.Prepare("https://master.invalid", "FAKE_CA", runtimeParameters(), &pb.RegisterRequest{}, true)
	if e != nil || !proto.Equal(q, original) {
		t.Fatal(e, "identity changed")
	}
	if _, e = s.Prepare("https://master.invalid", "FAKE_CA", runtimeParameters(), template(), false); e == nil {
		t.Fatal("new token replaced pending identity")
	}
	if e = s.Registered(&pb.RegisterResponse{PointId: 9007199254740993, Runtime: runtimeParameters(), ServerTime: timestamppb.Now()}); e != nil {
		t.Fatal(e)
	}
	if q, e = s.Prepare("https://master.invalid", "FAKE_CA", runtimeParameters(), &pb.RegisterRequest{}, true); e != nil || q != nil {
		t.Fatal(e)
	}
	if _, e = Open(p); e == nil {
		t.Fatal("concurrent process accepted")
	}
	if e = os.Chmod(filepath.Join(p, "state", "identity.json"), 0644); e != nil {
		t.Fatal(e)
	}
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	if _, e = Open(p); e == nil {
		t.Fatal("public identity file accepted")
	}
}

// U-063/U-064: pending results retain exact versions/content across restart and only exact committed receipts remove them.
func TestM405PendingResultRestartAndReceipt(t *testing.T) {
	p := root(t)
	s, e := Open(p)
	if e != nil {
		t.Fatal(e)
	}
	_, e = s.Prepare("https://master.invalid", "FAKE_CA", runtimeParameters(), template(), false)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Registered(&pb.RegisterResponse{PointId: 1, Runtime: runtimeParameters(), ServerTime: timestamppb.Now()}); e != nil {
		t.Fatal(e)
	}
	a := &pb.Assignment{TargetId: 1, RoundId: 2, TargetVersion: 3, PolicyVersion: 4, AssignmentVersion: 5, Ip: "127.0.0.1", Protocol: "PING", TimeoutMs: 1000, Deadline: timestamppb.New(time.Now().Add(time.Minute))}
	r := &pb.ProbeResult{TargetId: 1, RoundId: 2, TargetVersion: 3, PolicyVersion: 4, AssignmentVersion: 5, Success: false, ErrorCode: "PING_FAILED", CheckedAt: timestamppb.Now()}
	if e = s.Spool(a, r); e != nil {
		t.Fatal(e)
	}
	before := s.Batch()
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	s, e = Open(p)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if !s.Seen(a) || !proto.Equal(before, s.Batch()) {
		t.Fatal("pending content changed")
	}
	journalBefore, e := os.ReadFile(filepath.Join(p, "state", "identity.json"))
	if e != nil {
		t.Fatal(e)
	}
	snapshot, e := ReadSnapshot(p)
	if e != nil {
		t.Fatal(e)
	}
	if snapshot.PointID != 1 || !snapshot.Registered || snapshot.PendingCount != 1 || snapshot.PendingSHA256 == "" {
		t.Fatal(snapshot)
	}
	journalAfter, e := os.ReadFile(filepath.Join(p, "state", "identity.json"))
	if e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(journalBefore, journalAfter) {
		t.Fatal("snapshot changed the journal while daemon lock held")
	}
	digest, e := monitorproto.ResultDigest(before)
	if e != nil {
		t.Fatal(e)
	}
	ack := &pb.ResultsResponse{Sha256: "FAKE_WRONG", Receipts: []*pb.ResultReceipt{{TargetId: 1, RoundId: 2, Status: "LATE"}}}
	if e = s.Acknowledge(before, ack); e == nil {
		t.Fatal("wrong receipt accepted")
	}
	ack.Sha256 = digest
	if e = s.Acknowledge(before, ack); e != nil {
		t.Fatal(e)
	}
	if !s.Seen(a) || len(s.Batch().Results) != 0 {
		t.Fatal("receipt not persisted")
	}
	if e = s.Prune(a.Deadline.AsTime().UnixNano()); e != nil {
		t.Fatal(e)
	}
	if s.Seen(a) {
		t.Fatal("expired server round not pruned")
	}
}

// U-064: parent symlinks are rejected and no parent/other-product tree is traversed.
func TestM405SymlinkAndMissingIdentityMaterials(t *testing.T) {
	var e error
	p := root(t)
	if e = os.MkdirAll(p, 0700); e != nil {
		t.Fatal(e)
	}
	other := root(t)
	if e = os.MkdirAll(other, 0700); e != nil {
		t.Fatal(e)
	}
	if e = os.Symlink(other, filepath.Join(p, "state")); e != nil {
		t.Fatal(e)
	}
	if _, e = Open(p); e == nil {
		t.Fatal("symlink state accepted")
	}
	p = root(t)
	s, e := Open(p)
	if e != nil {
		t.Fatal(e)
	}
	_, e = s.Prepare("https://master.invalid", "FAKE_CA", runtimeParameters(), template(), false)
	if e != nil {
		t.Fatal(e)
	}
	s.Close()
	if e = os.Remove(filepath.Join(p, "state", "local-key.json")); e != nil {
		t.Fatal(e)
	}
	if _, e = Open(p); e == nil {
		t.Fatal("missing key silently recreated")
	}
}

// M4-05/U-064: the diagnostic path never initializes missing files or relaxes private permissions.
func TestM405SnapshotReadOnlyMissingAndPublicMaterials(t *testing.T) {
	p := root(t)
	if e := os.MkdirAll(filepath.Join(p, "state"), 0700); e != nil {
		t.Fatal(e)
	}
	if _, e := ReadSnapshot(p); e == nil {
		t.Fatal("missing identity accepted")
	}
	files, e := os.ReadDir(filepath.Join(p, "state"))
	if e != nil {
		t.Fatal(e)
	}
	if len(files) != 0 {
		t.Fatal("read-only diagnostic initialized state")
	}
	s, e := Open(p)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Prepare("https://master.invalid", "FAKE_CA", runtimeParameters(), template(), false); e != nil {
		t.Fatal(e)
	}
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	key := filepath.Join(p, "state", "local-key.json")
	if e = os.Chmod(key, 0644); e != nil {
		t.Fatal(e)
	}
	if _, e = ReadSnapshot(p); e == nil {
		t.Fatal("public key material accepted")
	}
	info, e := os.Stat(key)
	if e != nil {
		t.Fatal(e)
	}
	if info.Mode().Perm() != 0644 {
		t.Fatal("read-only diagnostic changed permissions")
	}
}
