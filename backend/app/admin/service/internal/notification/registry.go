// Package notification implements task-only delivery adapters. / 业务层不直接连接外部渠道。
package notification

import (
	"cdn-go/app/admin/service/internal/biz"
	"context"
	"fmt"
)

type Sender interface {
	Send(context.Context, biz.NotificationSnapshot) error
}
type Registry struct{ senders map[string]Sender }

func NewRegistry() *Registry                               { return &Registry{senders: map[string]Sender{}} }
func (r *Registry) Register(channel string, sender Sender) { r.senders[channel] = sender }
func (r *Registry) Send(ctx context.Context, event biz.NotificationSnapshot) error {
	sender, ok := r.senders[event.Channel]
	if !ok || sender == nil {
		return fmt.Errorf("NOTIFICATION_CHANNEL_UNAVAILABLE")
	}
	return sender.Send(ctx, event)
}
