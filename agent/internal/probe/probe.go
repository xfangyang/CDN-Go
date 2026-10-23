// Package probe checks responses from the real listeners of a rendered generation.
package probe

import (
	"bytes"
	"cdn-go/agent/internal/render"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func Check(ctx context.Context, plan render.Plan) error {
	if err := HTTP(ctx, plan.HTTP, plan.Version, plan.SHA256, plan.HTTPPage); err != nil {
		return err
	}
	return TLSReject(ctx, plan.HTTPS)
}

// HTTP requires the generation marker and deny page, not just a listening socket.
func HTTP(ctx context.Context, address string, version uint64, digest string, expectedPage ...string) (err error) {
	if !localAddress(address) {
		return fmt.Errorf("CONFIG_PROBE_ADDRESS_INVALID")
	}
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true, DialContext: (&net.Dialer{Timeout: time.Second}).DialContext}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+address+"/", nil)
	if err != nil {
		return err
	}
	request.Host = "cdn-go-invalid-probe.invalid"
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, response.Body.Close()) }()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1048577))
	if err != nil {
		return err
	}
	pageOK := bytes.Contains(raw, []byte("域名未配置"))
	if len(expectedPage) > 0 && expectedPage[0] != "" {
		pattern := regexp.QuoteMeta(expectedPage[0])
		pattern = strings.ReplaceAll(pattern, regexp.QuoteMeta("{{request_id}}"), "[0-9a-f]{32}")
		pageOK = regexp.MustCompile("(?s)\\A" + pattern + "\\z").Match(raw)
	}
	if len(raw) > 1048576 || response.StatusCode != 404 || response.Header.Get("Content-Type") != "text/html; charset=utf-8" || response.Header.Get("X-CDN-Config-Version") != strconv.FormatUint(version, 10) || response.Header.Get("X-CDN-Config-SHA256") != digest || !pageOK {
		return fmt.Errorf("CONFIG_HTTP_PROBE_MISMATCH")
	}
	return nil
}

type recordingConn struct {
	net.Conn
	incoming []byte
}

func (c *recordingConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if len(c.incoming)+n <= 4096 {
		c.incoming = append(c.incoming, b[:n]...)
	}
	return n, err
}

// TLSReject requires a real fatal unrecognized_name alert (112); reset/timeout is not success.
// No certificate validation bypass or guessed self-signed certificate is used. / U-042。
func TLSReject(ctx context.Context, address string) (err error) {
	if !localAddress(address) {
		return fmt.Errorf("CONFIG_PROBE_ADDRESS_INVALID")
	}
	conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", address)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	deadline := time.Now().Add(time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err = conn.SetDeadline(deadline); err != nil {
		return err
	}
	recorder := &recordingConn{Conn: conn}
	secure := tls.Client(recorder, &tls.Config{MinVersion: tls.VersionTLS12, ServerName: "cdn-go-invalid-probe.invalid"})
	err = secure.HandshakeContext(ctx)
	if err == nil {
		return fmt.Errorf("CONFIG_TLS_EXPECTED_REJECTION")
	}
	for raw := recorder.incoming; len(raw) >= 5; {
		n := int(binary.BigEndian.Uint16(raw[3:5]))
		if n > len(raw)-5 {
			break
		}
		if raw[0] == 21 && n == 2 && raw[5] == 2 && raw[6] == 112 {
			return nil
		}
		raw = raw[5+n:]
	}
	return errors.Join(fmt.Errorf("CONFIG_TLS_REJECTION_NOT_CONFIRMED"), err)
}

// Exchange is the protocol adapter seam for real TCP/UDP Stream fixtures and later typed Stream inputs.
// It sends application data and requires the expected reply; connect-only checks are insufficient.
func Exchange(ctx context.Context, network, address string, request, want []byte) (err error) {
	if !localAddress(address) || (network != "tcp" && network != "udp") || len(request) == 0 || len(want) == 0 || len(want) > 65536 {
		return fmt.Errorf("CONFIG_STREAM_PROBE_INVALID")
	}
	conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, network, address)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	deadline := time.Now().Add(time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err = conn.SetDeadline(deadline); err != nil {
		return err
	}
	if _, err = conn.Write(request); err != nil {
		return err
	}
	got := make([]byte, len(want))
	if _, err = io.ReadFull(conn, got); err != nil {
		return err
	}
	if !bytes.Equal(got, want) {
		return fmt.Errorf("CONFIG_STREAM_PROBE_MISMATCH")
	}
	return nil
}

func localAddress(address string) bool {
	host, port, err := net.SplitHostPort(address)
	ip := net.ParseIP(host)
	n, e := strconv.Atoi(port)
	return err == nil && e == nil && ip != nil && ip.IsLoopback() && n > 0 && n <= 65535 && strconv.Itoa(n) == port
}
