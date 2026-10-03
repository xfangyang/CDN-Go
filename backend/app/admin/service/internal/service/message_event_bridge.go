package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"
	"github.com/tx7do/kratos-transport/transport/sse"
)

type messageEvent struct {
	Stream sse.StreamID `json:"stream"`
	Event  *sse.Event   `json:"event"`
}

func messageEventChannel(client *redis.Client) string {
	// Redis PubSub 跨 DB 广播，显式携带 DB 防止不同部署串流。 / Redis PubSub spans databases, so namespace the channel by database.
	return fmt.Sprintf("cdn-go:admin:message-events:%d", client.Options().DB)
}

// RedisMessagePublisher 把最佳努力的实时事件交给 API，收件箱仍以数据库为准。 / Relay best-effort live events while the database remains authoritative.
type RedisMessagePublisher struct {
	client *redis.Client
	log    *bLogger.Helper
}

func NewRedisMessagePublisher(ctx *bootstrap.Context, client *redis.Client) *RedisMessagePublisher {
	return &RedisMessagePublisher{client: client, log: ctx.NewLoggerHelper("message-event/publisher")}
}

func (p *RedisMessagePublisher) Publish(ctx context.Context, stream sse.StreamID, event *sse.Event) {
	p.TryPublish(ctx, stream, event)
}

func (p *RedisMessagePublisher) TryPublish(ctx context.Context, stream sse.StreamID, event *sse.Event) bool {
	encoded, err := json.Marshal(messageEvent{Stream: stream, Event: event})
	if err != nil {
		p.log.Errorf(ctx, "encode message event: %v", err)
		return false
	}
	deadline, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	count, err := p.client.Publish(deadline, messageEventChannel(p.client), encoded).Result()
	if err != nil {
		p.log.Errorf(ctx, "publish message event: %v", err)
		return false
	}
	return count > 0
}

// MessageEventSubscriber 只有 API 进程订阅，再转发到自己的 SSE 流。 / Only API processes subscribe and forward to their local SSE streams.
type MessageEventSubscriber struct {
	client       *redis.Client
	publisher    InternalMessagePublisher
	log          *bLogger.Helper
	mu           sync.Mutex
	subscription *redis.PubSub
	cancel       context.CancelFunc
	done         chan struct{}
}

func NewMessageEventSubscriber(ctx *bootstrap.Context, client *redis.Client, publisher InternalMessagePublisher) *MessageEventSubscriber {
	return &MessageEventSubscriber{client: client, publisher: publisher, log: ctx.NewLoggerHelper("message-event/subscriber")}
}

func (s *MessageEventSubscriber) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.subscription != nil {
		return fmt.Errorf("message event subscriber already started")
	}
	if s.client == nil || s.publisher == nil {
		return fmt.Errorf("message event dependencies are required")
	}
	run, cancel := context.WithCancel(ctx)
	subscription := s.client.Subscribe(run, messageEventChannel(s.client))
	ready, stopReady := context.WithTimeout(run, 5*time.Second)
	_, err := subscription.Receive(ready)
	stopReady()
	if err != nil {
		cancel()
		return errors.Join(err, subscription.Close())
	}
	s.subscription, s.cancel, s.done = subscription, cancel, make(chan struct{})
	go s.receive(run, subscription, s.done)
	return nil
}

func (s *MessageEventSubscriber) receive(ctx context.Context, subscription *redis.PubSub, done chan struct{}) {
	defer close(done)
	for {
		message, err := subscription.ReceiveMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			s.log.Errorf(ctx, "receive message event: %v", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
			continue
		}
		var event messageEvent
		if err := json.Unmarshal([]byte(message.Payload), &event); err != nil {
			s.log.Errorf(ctx, "decode message event: %v", err)
			continue
		}
		userID, err := strconv.ParseUint(string(event.Stream), 10, 32)
		if err != nil || userID == 0 || event.Event == nil {
			s.log.Error(ctx, "invalid message event destination")
			continue
		}
		s.publisher.TryPublish(ctx, event.Stream, event.Event)
	}
}

func (s *MessageEventSubscriber) Stop(ctx context.Context) error {
	s.mu.Lock()
	if s.subscription == nil {
		s.mu.Unlock()
		return nil
	}
	subscription, cancel, done := s.subscription, s.cancel, s.done
	s.subscription, s.cancel, s.done = nil, nil, nil
	s.mu.Unlock()
	cancel()
	err := subscription.Close()
	select {
	case <-done:
		return err
	case <-ctx.Done():
		return errors.Join(err, ctx.Err())
	}
}
