package crawlerverify

import (
	"context"

	"cdn-go/agent/internal/ipsetban"
)

// ControlNode talks to the node through its local firewall control.
type ControlNode struct{ Control *ipsetban.Control }

// Questions implements Node.
func (n ControlNode) Questions(ctx context.Context, limit int) ([]Question, error) {
	raw, err := n.Control.DrainCrawlers(ctx, limit)
	if err != nil {
		return nil, err
	}
	out := make([]Question, 0, len(raw))
	for _, q := range raw {
		out = append(out, Question{Engine: q.Engine, IP: q.IP})
	}
	return out, nil
}

// Answer implements Node.
func (n ControlNode) Answer(ctx context.Context, engine, ip string, verified bool) error {
	return n.Control.CrawlerResult(ctx, engine, ip, verified)
}
