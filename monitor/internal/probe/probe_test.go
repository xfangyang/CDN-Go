package probe

import (
	"context"
	"crypto/x509"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/monitor/service/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func assignment(t *testing.T, address, protocol string) *pb.Assignment {
	t.Helper()
	ip, port, e := net.SplitHostPort(address)
	if e != nil {
		t.Fatal(e)
	}
	n, e := strconv.Atoi(port)
	if e != nil {
		t.Fatal(e)
	}
	return &pb.Assignment{TargetId: 1, RoundId: 2, TargetVersion: 3, PolicyVersion: 4, AssignmentVersion: 5, Ip: ip, Port: uint32(n), Protocol: protocol, Path: "/health?full=1", Host: "explicit.example.invalid", ExpectedStatus: 204, TimeoutMs: 500, Deadline: timestamppb.New(time.Now().Add(time.Second))}
}

// M4-05/R-MON-05: actual assigned IP/port/path/Host/status, with no DNS resolution or redirect.
func TestM405HTTPAndTCPExactTarget(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "explicit.example.invalid" || r.URL.RequestURI() != "/health?full=1" {
			t.Errorf("wrong target %s %s", r.Host, r.URL.RequestURI())
			w.WriteHeader(400)
			return
		}
		w.WriteHeader(204)
	}))
	defer s.Close()
	p := &Prober{}
	a := assignment(t, s.Listener.Addr().String(), "HTTP")
	if r := p.Check(t.Context(), a); !r.Success || r.TargetId != a.TargetId || r.RoundId != a.RoundId {
		t.Fatal(r)
	}
	a.ExpectedStatus = 200
	if r := p.Check(t.Context(), a); r.Success || r.ErrorCode != "HTTP_STATUS_MISMATCH" {
		t.Fatal(r)
	}
	a.Protocol = "TCP"
	if r := p.Check(t.Context(), a); !r.Success {
		t.Fatal(r)
	}
	var followed atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { followed.Add(1); w.WriteHeader(204) }))
	defer destination.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, destination.URL, http.StatusFound) }))
	defer redirect.Close()
	a = assignment(t, redirect.Listener.Addr().String(), "HTTP")
	a.ExpectedStatus = 302
	if r := p.Check(t.Context(), a); !r.Success {
		t.Fatal(r)
	}
	if followed.Load() != 0 {
		t.Fatal("redirect changed target")
	}
}

// M4-05: HTTPS validates certificate trust and requested virtual-host SNI.
func TestM405HTTPSVerification(t *testing.T) {
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "example.com" {
			t.Errorf("host %s", r.Host)
		}
		w.WriteHeader(204)
	}))
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.StartTLS()
	defer s.Close()
	a := assignment(t, s.Listener.Addr().String(), "HTTPS")
	a.Host = "example.com"
	p := &Prober{Roots: x509.NewCertPool()}
	if r := p.Check(t.Context(), a); r.Success {
		t.Fatal("untrusted TLS accepted")
	}
	p.Roots.AddCert(s.Certificate())
	if r := p.Check(t.Context(), a); !r.Success {
		t.Fatal(r)
	}
	a.Host = "wrong.example.invalid"
	if r := p.Check(t.Context(), a); r.Success {
		t.Fatal("wrong TLS hostname accepted")
	}
}

// M4-05: timeout cancels a real stalled HTTP exchange, not a fabricated success.
func TestM405ProbeTimeoutAndInvalidTargets(t *testing.T) {
	listener, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer listener.Close()
	done := make(chan struct{})
	defer close(done)
	go func() {
		c, e := listener.Accept()
		if e == nil {
			defer c.Close()
			<-done
		}
	}()
	a := assignment(t, listener.Addr().String(), "HTTP")
	a.TimeoutMs = 50
	p := &Prober{}
	started := time.Now()
	if r := p.Check(context.Background(), a); r.Success {
		t.Fatal(r)
	}
	if time.Since(started) > time.Second {
		t.Fatal("timeout ignored")
	}
	for _, path := range []string{"https://foreign.invalid/x", "//foreign.invalid/x", "/x\r\nHost: foreign.invalid"} {
		a.Path = path
		if r := p.Check(t.Context(), a); r.ErrorCode != "INVALID_ASSIGNMENT" {
			t.Fatal(r)
		}
	}
}
