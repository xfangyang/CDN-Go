//go:build integration

package data

import (
	"bufio"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/notification"
	masterTask "cdn-go/app/admin/service/internal/task"
	"context"
	"errors"
	"fmt"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"net"
	"net/textproto"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestM204PostgresWorkerRealSMTP uses the production sender over a loopback TCP SMTP peer. / 无外部邮箱。
func TestM204PostgresWorkerRealSMTP_U028(t *testing.T) {
	core := m202Repository(t, idempotencyPostgres(t, true), "postgres")
	repo := NewSystemRepo(core)
	ctx := context.Background()
	customer := m204CreateCustomer(t, core, "test-only-m204-smtp", true)
	m204Subscribe(t, repo, customer.UserId, true)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	cleanupCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	received := make(chan string, 10)
	var reject atomic.Bool
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			stop := context.AfterFunc(cleanupCtx, func() {
				if err := conn.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
					t.Errorf("close test SMTP: %v", err)
				}
			})
			m204SMTPConnection(t, conn, &reject, received)
			stop()
			if err := conn.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
				t.Errorf("close completed test SMTP: %v", err)
			}
		}
	}()
	t.Cleanup(func() {
		cancel()
		require.NoError(t, listener.Close())
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("SMTP peer did not stop")
		}
	})
	host, port, err := net.SplitHostPort(listener.Addr().String())
	require.NoError(t, err)
	numeric, err := strconv.Atoi(port)
	require.NoError(t, err)
	mail, err := core.GetMail(ctx)
	require.NoError(t, err)
	_, err = core.UpdateMail(ctx, &pb.UpdateMailSettingRequest{Data: &pb.MailSetting{Host: &host, Port: trans.Ptr(uint32(numeric))}, Revision: mail.Revision, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"host", "port"}}})
	require.NoError(t, err)
	registry := notification.NewRegistry()
	registry.Register("EMAIL", notification.NewEmail(core))
	worker := masterTask.NewSystemTasks(repo, registry, nil)
	worker.Now = func() time.Time { return core.Now() }
	first, err := repo.QueueNotification(ctx, m204Event(customer.UserId, "test-only-live-smtp"))
	require.NoError(t, err)
	require.NoError(t, worker.Dispatch(ctx, "", &struct{}{}))
	select {
	case body := <-received:
		require.Contains(t, body, "Test-only private body")
	case <-time.After(time.Second):
		t.Fatal("SMTP did not receive the real notification")
	}
	result, err := repo.GetNotificationTask(ctx, first.TaskID)
	require.NoError(t, err)
	require.Equal(t, "SUCCEEDED", result.Status)
	reject.Store(true)
	retry, err := repo.QueueNotification(ctx, m204Event(customer.UserId, "test-only-live-smtp-retry"))
	require.NoError(t, err)
	require.Error(t, worker.Dispatch(ctx, "", &struct{}{}))
	result, err = repo.GetNotificationTask(ctx, retry.TaskID)
	require.NoError(t, err)
	require.Equal(t, "RETRY", result.Status)
	clock := core.Now().Add(time.Minute)
	core.Now = func() time.Time { return clock }
	require.NoError(t, worker.Dispatch(ctx, "", &struct{}{}))
	select {
	case body := <-received:
		require.Contains(t, body, "Test-only private body")
	case <-time.After(time.Second):
		t.Fatal("retry did not reach the real SMTP peer")
	}
	result, err = repo.GetNotificationTask(ctx, retry.TaskID)
	require.NoError(t, err)
	require.Equal(t, "SUCCEEDED", result.Status)
	require.Equal(t, int32(2), result.Attempts)
	cancelled, err := repo.QueueNotification(ctx, m204Event(customer.UserId, "test-only-live-smtp-cancel"))
	require.NoError(t, err)
	m204Subscribe(t, repo, customer.UserId, false)
	require.NoError(t, worker.Dispatch(ctx, "", &struct{}{}))
	result, err = repo.GetNotificationTask(ctx, cancelled.TaskID)
	require.NoError(t, err)
	require.Equal(t, "CANCELLED", result.Status)
	require.Empty(t, received, "revoked consent must not produce an external SMTP effect")
}
func m204SMTPConnection(t *testing.T, conn net.Conn, reject *atomic.Bool, received chan<- string) {
	t.Helper()
	reader := textproto.NewReader(bufio.NewReader(conn))
	write := func(text string) bool { _, err := fmt.Fprint(conn, text+"\r\n"); return err == nil }
	if !write("220 test-only localhost") {
		return
	}
	for {
		line, err := reader.ReadLine()
		if err != nil {
			return
		}
		switch {
		case strings.HasPrefix(line, "EHLO"), strings.HasPrefix(line, "HELO"):
			if !write("250 test-only localhost") {
				return
			}
		case strings.HasPrefix(line, "MAIL FROM:"), strings.HasPrefix(line, "RCPT TO:"):
			if !write("250 OK") {
				return
			}
		case line == "DATA":
			if reject.Swap(false) {
				if !write("451 test-only transient rejection") {
					return
				}
				continue
			}
			if !write("354 send data") {
				return
			}
			body, err := reader.ReadDotBytes()
			if err != nil {
				return
			}
			received <- string(body)
			if !write("250 accepted") {
				return
			}
		case line == "QUIT":
			write("221 bye")
			return
		default:
			if !write("250 OK") {
				return
			}
		}
	}
}
