package monitorproto

import (
	"bytes"
	"encoding/base64"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/monitor/service/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// M4-05/U-063: fixed assignment versions and complete acknowledgement identity are wire requirements.
func TestM405WireValidationAndReceipts(t *testing.T) {
	runtime := &pb.RuntimeParameters{HeartbeatIntervalSeconds: 10, PollIntervalSeconds: 2, RequestTimeoutMs: 1000, Concurrency: 4}
	if e := ValidateRuntime(runtime); e != nil {
		t.Fatal(e)
	}
	q := &pb.RegisterRequest{InstallToken: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0xFA}, 32)), InstallationId: "00000000-0000-4000-8000-000000000001", RegistrationRequestId: "00000000-0000-4000-8000-000000000002", Credential: bytes.Repeat([]byte{'F'}, 32), Hostname: "FAKE_MONITOR", Os: "linux", Arch: "amd64", MonitorVersion: "1.0.0-test-only", Capabilities: []string{"probe.ping.v1"}}
	if e := ValidateRegister(q); e != nil {
		t.Fatal(e)
	}
	for _, change := range []func(*pb.RegisterRequest){func(q *pb.RegisterRequest) { q.InstallToken = "FAKE_NOT_A_TOKEN" }, func(q *pb.RegisterRequest) { q.InstallationId = q.InstallationId + "A" }, func(q *pb.RegisterRequest) { q.Credential = nil }, func(q *pb.RegisterRequest) { q.Os = "FAKE_OTHER" }, func(q *pb.RegisterRequest) { q.Capabilities = []string{"probe.ping.v1", "probe.ping.v1"} }} {
		copy := proto.Clone(q).(*pb.RegisterRequest)
		change(copy)
		if ValidateRegister(copy) == nil {
			t.Fatal("invalid registration accepted")
		}
	}
	if ValidateHeartbeat(&pb.HeartbeatRequest{MonitorVersion: q.MonitorVersion, Capabilities: q.Capabilities}) != nil {
		t.Fatal("valid heartbeat refused")
	}
	if Decode([]byte(`{"unknown":"FAKE"}`), new(pb.HeartbeatRequest)) == nil {
		t.Fatal("unknown wire field accepted")
	}
	a := &pb.Assignment{TargetId: 1, RoundId: 2, TargetVersion: 3, PolicyVersion: 4, AssignmentVersion: 5, Ip: "127.0.0.1", Protocol: "HTTP", Port: 8080, Path: "/health", ExpectedStatus: 204, TimeoutMs: 200, Deadline: timestamppb.New(time.Now().Add(time.Second))}
	if ValidateAssignment(a) != nil {
		t.Fatal("valid assignment refused")
	}
	r := &pb.ProbeResult{TargetId: a.TargetId, RoundId: a.RoundId, TargetVersion: a.TargetVersion, PolicyVersion: a.PolicyVersion, AssignmentVersion: a.AssignmentVersion, Success: true, CheckedAt: timestamppb.Now()}
	results := &pb.ResultsRequest{Results: []*pb.ProbeResult{r}}
	digest, e := ResultDigest(results)
	if e != nil {
		t.Fatal(e)
	}
	ack := &pb.ResultsResponse{Sha256: digest, Receipts: []*pb.ResultReceipt{{TargetId: 1, RoundId: 2, Status: "DUPLICATE"}}}
	if e = ValidateReceipts(results, ack); e != nil {
		t.Fatal(e)
	}
	for _, change := range []func(*pb.ResultsResponse){func(a *pb.ResultsResponse) { a.Sha256 = "FAKE" }, func(a *pb.ResultsResponse) { a.Receipts[0].RoundId++ }, func(a *pb.ResultsResponse) { a.Receipts[0].Status = "FAKE_UNCOMMITTED" }, func(a *pb.ResultsResponse) { a.Receipts = append(a.Receipts, a.Receipts[0]) }} {
		copy := proto.Clone(ack).(*pb.ResultsResponse)
		change(copy)
		if ValidateReceipts(results, copy) == nil {
			t.Fatal("incomplete/conflicting receipt accepted")
		}
	}
	results.Results = append(results.Results, proto.Clone(r).(*pb.ProbeResult))
	if ValidateResults(results) == nil {
		t.Fatal("duplicate target/round result accepted")
	}
}
