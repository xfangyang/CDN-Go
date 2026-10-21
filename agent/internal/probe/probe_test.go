package probe

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// M3-04 / U-042: matching version, body and TLS alert; transport errors never mean healthy.
func TestM304ProtocolProbes(t *testing.T) {
	digest := strings.Repeat("a", 64)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-CDN-Config-Version", "1")
		w.Header().Set("X-CDN-Config-SHA256", digest)
		w.WriteHeader(404)
		io.WriteString(w, "域名未配置")
	}))
	defer s.Close()
	address := strings.TrimPrefix(s.URL, "http://")
	if err := HTTP(t.Context(), address, 1, digest); err != nil {
		t.Fatal(err)
	}
	if HTTP(t.Context(), address, 2, digest) == nil {
		t.Fatal("old worker passed readiness")
	}
	if HTTP(t.Context(), address, 1, strings.Repeat("b", 64)) == nil {
		t.Fatal("wrong digest passed readiness")
	}
	for _, alert := range []byte{112, 40, 0} {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			conn, e := listener.Accept()
			if e != nil {
				return
			}
			defer conn.Close()
			b := make([]byte, 4096)
			conn.Read(b)
			if alert != 0 {
				conn.Write([]byte{21, 3, 3, 0, 2, 2, alert})
			}
		}()
		err = TLSReject(t.Context(), listener.Addr().String())
		listener.Close()
		if (err == nil) != (alert == 112) {
			t.Fatal("TLS alert/reset classification differs", alert, err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if TLSReject(ctx, "127.0.0.1:1") == nil {
		t.Fatal("connection refusal counted as TLS rejection")
	}
}

// M3-04: actual TCP/UDP application exchanges and mismatch cases.
func TestM304StreamProtocolAdapters(t *testing.T) {
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcp.Close()
	go func() {
		for {
			c, e := tcp.Accept()
			if e != nil {
				return
			}
			go func() { defer c.Close(); raw := make([]byte, 4); io.ReadFull(c, raw); c.Write([]byte("pong")) }()
		}
	}()
	udp, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	go func() {
		for {
			raw := make([]byte, 32)
			_, a, e := udp.ReadFrom(raw)
			if e != nil {
				return
			}
			udp.WriteTo([]byte("pong"), a)
		}
	}()
	for _, item := range []struct{ network, address string }{{"tcp", tcp.Addr().String()}, {"udp", udp.LocalAddr().String()}} {
		if err = Exchange(t.Context(), item.network, item.address, []byte("ping"), []byte("pong")); err != nil {
			t.Fatal(err)
		}
		if Exchange(t.Context(), item.network, item.address, []byte("ping"), []byte("FAIL")) == nil {
			t.Fatal("wrong Stream reply passed")
		}
	}
	if Exchange(t.Context(), "unix", "/tmp/unused", nil, nil) == nil {
		t.Fatal("invalid adapter accepted")
	}
}
