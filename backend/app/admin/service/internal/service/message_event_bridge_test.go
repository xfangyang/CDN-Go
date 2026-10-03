package service

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"
	"github.com/tx7do/kratos-transport/transport/sse"
)

type bridgeRecordingPublisher struct{ events chan messageEvent }

func (p *bridgeRecordingPublisher) Publish(ctx context.Context, stream sse.StreamID, event *sse.Event) {
	p.TryPublish(ctx, stream, event)
}
func (p *bridgeRecordingPublisher) TryPublish(_ context.Context, stream sse.StreamID, event *sse.Event) bool {
	p.events <- messageEvent{Stream: stream, Event: event}
	return true
}

// M0-08：两个独立客户端桥接事件，停止后重建订阅，并隔离其他 Redis DB。 / Separate clients relay live events, survive subscriber restart, and isolate other databases.
func TestM008MessageEventBridge(t *testing.T) {
	cache := miniredis.RunT(t)
	producer := redis.NewClient(&redis.Options{Addr: cache.Addr(), DB: 1})
	consumer := redis.NewClient(&redis.Options{Addr: cache.Addr(), DB: 1})
	foreign := redis.NewClient(&redis.Options{Addr: cache.Addr(), DB: 2})
	t.Cleanup(func() {
		require.NoError(t, producer.Close())
		require.NoError(t, consumer.Close())
		require.NoError(t, foreign.Close())
	})
	ctx := bootstrap.NewContextWithParam(context.Background(), nil, nil, bLogger.NopLogger())
	destination := &bridgeRecordingPublisher{events: make(chan messageEvent, 4)}
	subscriber := NewMessageEventSubscriber(ctx, consumer, destination)
	publisher := NewRedisMessagePublisher(ctx, producer)
	for range 2 {
		require.NoError(t, subscriber.Start(context.Background()))
		require.Error(t, subscriber.Start(context.Background()))
		event := &sse.Event{ID: []byte("fake-event"), Event: []byte("notification"), Data: []byte(`{"messageId":42}`)}
		require.True(t, publisher.TryPublish(context.Background(), "42", event))
		select {
		case received := <-destination.events:
			require.Equal(t, sse.StreamID("42"), received.Stream)
			require.Equal(t, event, received.Event)
		case <-time.After(2 * time.Second):
			t.Fatal("event was not relayed")
		}
		require.False(t, NewRedisMessagePublisher(ctx, foreign).TryPublish(context.Background(), "42", event))
		require.NoError(t, subscriber.Stop(context.Background()))
		require.NoError(t, subscriber.Stop(context.Background()))
	}
	require.Empty(t, destination.events)
}

// M0-08：依赖缺失不得静默启动一个无用订阅者。 / Missing dependencies cannot silently start an ineffective subscriber.
func TestM008MessageEventMissingDependencies(t *testing.T) {
	ctx := bootstrap.NewContextWithParam(context.Background(), nil, nil, bLogger.NopLogger())
	require.Error(t, NewMessageEventSubscriber(ctx, nil, nil).Start(context.Background()))
}
