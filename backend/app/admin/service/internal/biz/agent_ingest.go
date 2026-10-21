package biz

import "context"

type agentIngestKey struct{}

// WithAgentIngest is an internal persistence scope, never decoded from a client. / R-LIC-05 心跳例外限列。
func WithAgentIngest(ctx context.Context) context.Context {
	return context.WithValue(ctx, agentIngestKey{}, true)
}
func AgentIngest(ctx context.Context) bool { v, _ := ctx.Value(agentIngestKey{}).(bool); return v }
