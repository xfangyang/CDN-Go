package mailer

import (
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"net"
	"strconv"
	"testing"
	"time"
)

// M1-05: the timeout covers the SMTP greeting, not just TCP dialing.
// SMTP 服务接受连接后不响应时也必须按上下文截止时间返回。
func TestM105SMTPGreetingDeadline(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { require.NoError(t, l.Close()) }()
	accepted := make(chan net.Conn, 1)
	go func() {
		c, e := l.Accept()
		if e == nil {
			accepted <- c
		}
	}()
	_, port, err := net.SplitHostPort(l.Addr().String())
	require.NoError(t, err)
	p, err := strconv.ParseUint(port, 10, 32)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	err = SendMail(ctx, SmtpConfig{Host: "127.0.0.1", Port: uint32(p), From: "test-only@example.invalid", TlsMode: "NONE"}, []string{"test-only@example.invalid"}, "TEST ONLY", "TEST ONLY")
	require.Error(t, err)
	require.Less(t, time.Since(start), 2*time.Second)
	select {
	case c := <-accepted:
		e := c.Close()
		require.True(t, e == nil || errors.Is(e, net.ErrClosed))
	case <-time.After(time.Second):
		t.Fatal("test SMTP connection not accepted")
	}
}
