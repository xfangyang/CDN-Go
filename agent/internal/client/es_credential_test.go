package client

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/agentproto"
)

func TestM307ESCredentialHMACUsesOnlyOwnNode(t *testing.T) {
	secret := bytes.Repeat([]byte{0x54}, 32)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, e := io.ReadAll(r.Body)
		if e != nil {
			t.Error(e)
		}
		if r.Method != "POST" || r.URL.Path != "/agent/v1/es-credential" || string(raw) != "{}" || r.Header.Get(agentproto.HeaderNodeID) != "77" {
			t.Error("credential request chose an unrelated endpoint or node")
		}
		e = agentproto.Verify(r.Context(), agentproto.Request{NodeID: 77, Method: r.Method, Path: r.URL.EscapedPath(), Timestamp: r.Header.Get(agentproto.HeaderTimestamp), Nonce: r.Header.Get(agentproto.HeaderNonce), Signature: r.Header.Get(agentproto.HeaderSignature), Body: raw}, secret, time.Now(), onlyNonce{})
		if e != nil {
			t.Error(e)
		}
		response, e := agentproto.Encode(&pb.ESCredentialResponse{KeyId: "TEST_ONLY_ID", ApiKey: "TEST_ONLY_KEY", Generation: 2})
		if e != nil {
			t.Error(e)
		}
		_, _ = w.Write(response)
	}))
	defer server.Close()
	c := &Client{HTTP: server.Client(), BaseURL: server.URL, NodeID: 77, Credential: secret, Now: time.Now}
	value, e := c.ESCredential(t.Context())
	if e != nil || value.KeyId != "TEST_ONLY_ID" || value.Generation != 2 {
		t.Fatal("credential handoff failed")
	}
}

// Section C: "ES not configured" is an expected state and is told apart from real faults.
func TestSectionCESUnconfiguredIsRecognised(t *testing.T) {
	err := HTTPFailure(503, []byte(`{"code":503,"reason":"AGENT_ES_UNCONFIGURED","message":"Agent request rejected"}`))
	if !ESUnconfigured(err) {
		t.Fatal("503 AGENT_ES_UNCONFIGURED not recognised")
	}
	if ESUnconfigured(HTTPFailure(503, []byte(`{"reason":"AGENT_UNAVAILABLE"}`))) || ESUnconfigured(HTTPFailure(500, []byte(`{"reason":"AGENT_ES_UNCONFIGURED"}`))) || ESUnconfigured(nil) {
		t.Fatal("other failures treated as unconfigured")
	}
}
