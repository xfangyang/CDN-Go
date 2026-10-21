package data

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

type AgentNonceCache struct{ Client *redis.Client }

func (c *AgentNonceCache) Claim(ctx context.Context, id uint64, nonce string, ttl time.Duration) (bool, error) {
	if c == nil || c.Client == nil {
		return false, fmt.Errorf("agent nonce Redis is unavailable")
	}
	return c.Client.SetNX(ctx, "cdn-go:agent:v1:nonce:"+strconv.FormatUint(id, 10)+":"+nonce, "1", ttl).Result()
}

type AgentWakeup struct{ Client *redis.Client }

func agentChannel(id uint64) string { return "cdn-go:agent:v1:wake:" + strconv.FormatUint(id, 10) }
func (c *AgentWakeup) Notify(ctx context.Context, id uint64) error {
	return c.Client.Publish(ctx, agentChannel(id), "changed").Err()
}
func (c *AgentWakeup) Watch(ctx context.Context, id uint64) (<-chan struct{}, func() error, error) {
	if c == nil || c.Client == nil {
		return nil, nil, fmt.Errorf("agent notification Redis is unavailable")
	}
	subscription := c.Client.Subscribe(ctx, agentChannel(id))
	if _, err := subscription.Receive(ctx); err != nil {
		closeErr := subscription.Close()
		return nil, nil, fmt.Errorf("subscribe agent notifications: %w", errors.Join(err, closeErr))
	}
	watchCtx, cancel := context.WithCancel(ctx)
	out := make(chan struct{}, 1)
	messages := subscription.Channel()
	var once sync.Once
	var closeErr error
	var wg sync.WaitGroup
	wg.Add(1)
	closeWatch := func() error {
		once.Do(func() { cancel(); closeErr = subscription.Close(); wg.Wait() })
		return closeErr
	}
	go func() {
		defer wg.Done()
		for {
			select {
			case <-watchCtx.Done():
				return
			case _, ok := <-messages:
				if !ok {
					return
				}
				select {
				case out <- struct{}{}:
				default:
				}
			}
		}
	}()
	return out, closeWatch, nil
}
