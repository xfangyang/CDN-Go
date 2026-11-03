package probe

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"

	pb "cdn-go/api/gen/go/cdn/monitor/service/v1"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/monitorproto"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type Prober struct{ Roots *x509.CertPool }

func New(caFile string) (*Prober, error) {
	roots, e := x509.SystemCertPool()
	if e != nil {
		return nil, e
	}
	if caFile != "" {
		raw, e := crypto.ReadPrivateFile(caFile, 1<<20)
		if e != nil {
			return nil, e
		}
		defer clear(raw)
		if !roots.AppendCertsFromPEM(raw) {
			return nil, errors.New("MONITOR_PROBE_CA_INVALID")
		}
	}
	return &Prober{Roots: roots}, nil
}
func CheckPINGCapability() error {
	p, e := icmp.ListenPacket("ip4:icmp", "0.0.0.0")
	if e != nil {
		return errors.New("MONITOR_PING_CAPABILITY_REQUIRED")
	}
	return p.Close()
}

// Check connects only to the assigned literal IP, preserves Host/SNI, and never redirects.
func (p *Prober) Check(ctx context.Context, a *pb.Assignment) *pb.ProbeResult {
	started := time.Now()
	r := &pb.ProbeResult{TargetId: a.GetTargetId(), RoundId: a.GetRoundId(), TargetVersion: a.GetTargetVersion(), PolicyVersion: a.GetPolicyVersion(), AssignmentVersion: a.GetAssignmentVersion(), CheckedAt: timestamppb.New(started)}
	if monitorproto.ValidateAssignment(a) != nil {
		r.ErrorCode = "INVALID_ASSIGNMENT"
		return r
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(a.TimeoutMs)*time.Millisecond)
	defer cancel()
	code := ""
	switch a.Protocol {
	case "HTTP", "HTTPS":
		code = p.http(ctx, a)
	case "TCP":
		c, e := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(a.Ip, strconv.FormatUint(uint64(a.Port), 10)))
		if e != nil {
			code = "TCP_CONNECT_FAILED"
		} else if c.Close() != nil {
			code = "TCP_CLOSE_FAILED"
		}
	case "PING":
		if ping(ctx, a.Ip) != nil {
			code = "PING_FAILED"
		}
	}
	r.LatencyMs = uint64(time.Since(started) / time.Millisecond)
	r.Success = code == ""
	r.ErrorCode = code
	return r
}
func (p *Prober) http(ctx context.Context, a *pb.Assignment) string {
	scheme := strings.ToLower(a.Protocol)
	address := net.JoinHostPort(a.Ip, strconv.FormatUint(uint64(a.Port), 10))
	req, e := http.NewRequestWithContext(ctx, "GET", scheme+"://"+address+a.Path, nil)
	if e != nil {
		return "HTTP_REQUEST_INVALID"
	}
	name := a.Ip
	if a.Host != "" {
		req.Host = a.Host
		name = a.Host
		if host, _, e := net.SplitHostPort(a.Host); e == nil {
			name = host
		} else {
			name = strings.Trim(name, "[]")
		}
	}
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true, MaxResponseHeaderBytes: 64 << 10, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: p.Roots, ServerName: name}, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", address)
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	reply, e := client.Do(req)
	if e != nil {
		return "HTTP_CONNECT_OR_TLS_FAILED"
	}
	closeErr := reply.Body.Close()
	if uint32(reply.StatusCode) != a.ExpectedStatus {
		return "HTTP_STATUS_MISMATCH"
	}
	if closeErr != nil {
		return "HTTP_CLOSE_FAILED"
	}
	return ""
}
func ping(ctx context.Context, ip string) (err error) {
	addr, e := netip.ParseAddr(ip)
	if e != nil {
		return e
	}
	network, local, protocol := "ip4:icmp", "0.0.0.0", 1
	var typ, replyType icmp.Type = ipv4.ICMPTypeEcho, ipv4.ICMPTypeEchoReply
	if addr.Is6() {
		network, local, protocol = "ip6:ipv6-icmp", "::", 58
		typ, replyType = ipv6.ICMPTypeEchoRequest, ipv6.ICMPTypeEchoReply
	}
	conn, e := icmp.ListenPacket(network, local)
	if e != nil {
		return e
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	if deadline, ok := ctx.Deadline(); ok {
		if e = conn.SetDeadline(deadline); e != nil {
			return e
		}
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()
	challenge := make([]byte, 32)
	if _, e = rand.Read(challenge); e != nil {
		return e
	}
	id := os.Getpid() & 0xffff
	seq := int(challenge[0])<<8 | int(challenge[1])
	wire, e := (&icmp.Message{Type: typ, Code: 0, Body: &icmp.Echo{ID: id, Seq: seq, Data: challenge}}).Marshal(nil)
	if e != nil {
		return e
	}
	if _, e = conn.WriteTo(wire, &net.IPAddr{IP: net.ParseIP(ip)}); e != nil {
		return e
	}
	buffer := make([]byte, 1500)
	for {
		n, peer, e := conn.ReadFrom(buffer)
		if e != nil {
			return e
		}
		if peer.String() != ip {
			continue
		}
		m, e := icmp.ParseMessage(protocol, buffer[:n])
		if e != nil || m.Type != replyType || m.Code != 0 {
			continue
		}
		echo, ok := m.Body.(*icmp.Echo)
		if ok && echo.ID == id && echo.Seq == seq && bytes.Equal(echo.Data, challenge) {
			return nil
		}
	}
}
