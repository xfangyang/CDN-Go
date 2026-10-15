// Package testsmtp is a loopback-only SMTP sink for disposable integration/browser tests.
// 仅测试使用；拒绝真实收件地址，内容不记录日志。
package testsmtp

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Message struct{ To, Body string }
type Server struct {
	listener  net.Listener
	mu        sync.Mutex
	conns     map[net.Conn]bool
	messages  []Message
	closed    bool
	wg        sync.WaitGroup
	failure   atomic.Bool
	onMessage func(Message) error
}

func New(onMessage ...func(Message) error) (*Server, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &Server{listener: l, conns: map[net.Conn]bool{}}
	if len(onMessage) > 0 {
		s.onMessage = onMessage[0]
	}
	s.wg.Add(1)
	go s.accept()
	return s, nil
}
func (s *Server) Addr() string { return s.listener.Addr().String() }
func (s *Server) Fail(v bool)  { s.failure.Store(v) }
func (s *Server) Messages() []Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Message(nil), s.messages...)
}
func (s *Server) Wait(ctx context.Context, to string) (Message, error) {
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		for _, m := range s.Messages() {
			if m.To == to {
				return m, nil
			}
		}
		select {
		case <-ctx.Done():
			return Message{}, ctx.Err()
		case <-ticker.C:
		}
	}
}
func (s *Server) Close() error {
	s.mu.Lock()
	s.closed = true
	err := s.listener.Close()
	for conn := range s.conns {
		err = errors.Join(err, conn.Close())
	}
	s.mu.Unlock()
	s.wg.Wait()
	return err
}
func (s *Server) accept() {
	defer s.wg.Done()
	for {
		c, err := s.listener.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			if err = c.Close(); err != nil {
				return
			}
			return
		}
		s.conns[c] = true
		s.wg.Add(1)
		s.mu.Unlock()
		go func() {
			defer s.wg.Done()
			defer func() {
				s.mu.Lock()
				delete(s.conns, c)
				s.mu.Unlock()
				if err := c.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
					s.failure.Store(true)
				}
			}()
			s.serve(c)
		}()
	}
}
func (s *Server) serve(c net.Conn) {
	if err := c.SetDeadline(time.Now().Add(time.Minute)); err != nil {
		return
	}
	rw := bufio.NewReadWriter(bufio.NewReader(io.LimitReader(c, 1<<20)), bufio.NewWriter(c))
	reply := func(value string) error {
		if _, err := fmt.Fprintln(rw, value+"\r"); err != nil {
			return err
		}
		return rw.Flush()
	}
	if reply("220 test-only SMTP sink") != nil {
		return
	}
	to := ""
	for {
		line, err := textproto.NewReader(rw.Reader).ReadLine()
		if err != nil {
			return
		}
		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "EHLO "), strings.HasPrefix(upper, "HELO "), strings.HasPrefix(upper, "MAIL FROM:"), upper == "RSET":
			err = reply("250 OK")
		case strings.HasPrefix(upper, "RCPT TO:"):
			to = strings.Trim(strings.TrimSpace(line[len("RCPT TO:"):]), "<>")
			if !strings.HasSuffix(to, "@example.invalid") {
				err = reply("550 test sink rejects non-test recipients")
			} else {
				err = reply("250 OK")
			}
		case upper == "DATA":
			if s.failure.Load() {
				err = reply("451 test-only transient SMTP failure")
				break
			}
			if to == "" {
				err = reply("503 recipient required")
				break
			}
			if err = reply("354 end with dot"); err != nil {
				return
			}
			raw, e := textproto.NewReader(rw.Reader).ReadDotBytes()
			if e != nil {
				return
			}
			message := Message{to, string(raw)}
			if s.onMessage != nil {
				if e = s.onMessage(message); e != nil {
					err = reply("451 test-only sink persistence failed")
					break
				}
			}
			s.mu.Lock()
			s.messages = append(s.messages, message)
			s.mu.Unlock()
			err = reply("250 accepted")
		case upper == "QUIT":
			if reply("221 closing") != nil {
				return
			}
			return
		default:
			err = reply("502 unsupported test command")
		}
		if err != nil {
			return
		}
	}
}
