package monitorproto

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"cdn-go/pkg/agentproto"
)

type nonceStore struct {
	claimed     bool
	calls       int
	unavailable bool
}

func (s *nonceStore) Claim(_ context.Context, _ uint64, _ string, retention time.Duration) (bool, error) {
	s.calls++
	if retention != NonceRetention {
		panic("incorrect retention")
	}
	if s.unavailable {
		return false, errors.New("FAKE unavailable")
	}
	if s.claimed {
		return false, nil
	}
	s.claimed = true
	return true, nil
}

// M4-05/§10.12: signed raw bytes, independent identity/path and closed replay store.
func TestM405MonitorSignatureIsolation(t *testing.T) {
	key := []byte(strings.Repeat("F", 32)) // Obvious fake credential.
	if len(key) != 32 {
		t.Fatal(len(key))
	}
	r := Request{Method: "POST", Path: "/monitor/v1/results", PointID: 7, Timestamp: "1800000000", Nonce: strings.Repeat("a", 32), Body: []byte(`{"results":[]}`)}
	sig, e := Sign(r, key)
	if e != nil {
		t.Fatal(e)
	}
	r.Signature = sig
	s := &nonceStore{}
	if e = Verify(t.Context(), r, key, time.Unix(1800000000, 0), s); e != nil {
		t.Fatal(e)
	}
	if e = Verify(t.Context(), r, key, time.Unix(1800000000, 0), s); !errors.Is(e, ErrReplay) {
		t.Fatal(e)
	}
	copy := r
	copy.Body = append([]byte{}, r.Body...)
	copy.Body = append(copy.Body, ' ')
	if e = Verify(t.Context(), copy, key, time.Unix(1800000000, 0), &nonceStore{}); !errors.Is(e, ErrSignature) {
		t.Fatal(e)
	}
	for _, path := range []string{"/agent/v1/results", "/monitor/v1/results?x=1", "/monitor/v1/results#x", "https://example.invalid/monitor/v1/results"} {
		copy = r
		copy.Path = path
		if _, e = Sign(copy, key); e == nil {
			t.Fatal(path)
		}
	}
	if _, e = agentproto.Sign(agentproto.Request{Method: r.Method, Path: r.Path, NodeID: r.PointID, Timestamp: r.Timestamp, Nonce: r.Nonce, Body: r.Body}, key); e == nil {
		t.Fatal("monitor request accepted in Agent scope")
	}
	for _, delta := range []int64{-300, 300} {
		if e = Verify(t.Context(), r, key, time.Unix(1800000000+delta, 0), &nonceStore{}); e != nil {
			t.Fatal(e)
		}
	}
	if e = Verify(t.Context(), r, key, time.Unix(1800000301, 0), &nonceStore{}); !errors.Is(e, ErrTimestamp) {
		t.Fatal(e)
	}
	if e = Verify(t.Context(), r, key, time.Unix(1800000000, 0), nil); !errors.Is(e, ErrNonceStore) {
		t.Fatal(e)
	}
	if e = Verify(t.Context(), r, key, time.Unix(1800000000, 0), &nonceStore{unavailable: true}); !errors.Is(e, ErrNonceStore) {
		t.Fatal(e)
	}
	if !strings.HasPrefix(NonceKey(7, r.Nonce), "cdn:monitor:nonce:7:") || strings.Contains(CredentialAAD(7), "agent") {
		t.Fatal("cross-scope namespace")
	}
}
