package client

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/configbundle"
)

func TestM303ConfigDownloadVerifiesWireNodeVersionAndEnvelope(t *testing.T) {
	public, private, e := ed25519.GenerateKey(rand.Reader)
	m303OK(t, e)
	b := configbundle.Empty(configbundle.Node{ID: "11", AreaID: "1", Type: "L1", Name: "TEST ONLY client", IPs: []string{"192.0.2.11"}}, configbundle.Keys{Day: "2026-10-21", Current: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))})
	wire, e := configbundle.Encode(b)
	m303OK(t, e)
	for _, kind := range []string{"valid", "wrong-node", "wrong-version", "tampered-wire", "invalid-envelope", "rejected"} {
		t.Run(kind, func(t *testing.T) {
			body := bytes.Clone(wire)
			m := configbundle.Metadata{NodeID: 11, Version: 42, Schema: 1, SHA256: configbundle.SHA256(body), Size: int64(len(body))}
			switch kind {
			case "wrong-node":
				m.NodeID++
			case "wrong-version":
				m.Version++
			case "invalid-envelope":
				body = []byte("TEST ONLY not a gzip envelope")
				m.SHA256 = configbundle.SHA256(body)
				m.Size = int64(len(body))
			}
			m.Signature, e = configbundle.Sign(private, m)
			m303OK(t, e)
			if kind == "tampered-wire" {
				body[0] ^= 1
			}
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				m303Check(t, r.Header.Get("X-Signature") != "")
				if kind == "rejected" {
					w.WriteHeader(404)
					_, _ = w.Write([]byte(`{"reason":"AGENT_NOT_FOUND"}`))
					return
				}
				w.Header().Set("Content-Type", "application/gzip")
				w.Header().Set("Content-Length", fmt.Sprint(len(body)))
				w.Header().Set(configbundle.HeaderSHA256, m.SHA256)
				w.Header().Set(configbundle.HeaderSignature, m.Signature)
				w.Header().Set(configbundle.HeaderSchema, "1")
				_, _ = w.Write(body)
			}))
			defer server.Close()
			c := &Client{HTTP: server.Client(), BaseURL: server.URL, NodeID: 11, Credential: bytes.Repeat([]byte{2}, 32), Now: time.Now}
			got, meta, e := c.Config(t.Context(), 42, public)
			if kind == "valid" {
				m303OK(t, e)
				m303Check(t, bytes.Equal(wire, got))
				m303Check(t, meta.Version == 42)
				clear(got)
			} else {
				m303Check(t, e != nil)
				m303Check(t, got == nil)
			}
		})
	}
	c := &Client{}
	_, _, e = c.Config(t.Context(), 0, public)
	m303Check(t, e != nil)
	m303Check(t, c.ConfigResult(t.Context(), nil) != nil)
}
func TestM303ConfigResultUsesMachineSignedPath(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m303Check(t, r.URL.Path == "/agent/v1/configs/42/result")
		m303Check(t, r.Method == "POST")
		m303Check(t, r.Header.Get("X-Signature") != "")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	c := &Client{HTTP: server.Client(), BaseURL: server.URL, NodeID: 11, Credential: bytes.Repeat([]byte{2}, 32), Now: time.Now}
	m303OK(t, c.ConfigResult(t.Context(), &pb.ConfigResultRequest{Version: 42, Status: "APPLIED"}))
}

func m303OK(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func m303Check(t *testing.T, ok bool) {
	t.Helper()
	if !ok {
		t.Error("M3-03 configuration contract assertion failed")
	}
}
