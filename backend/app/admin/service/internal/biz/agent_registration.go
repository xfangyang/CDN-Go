package biz

import (
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/agentproto"
	"context"
	"crypto/ed25519"
	"time"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func AgentError(reason string) error {
	code := 400
	switch reason {
	case "AUTHENTICATION_FAILED", "CREDENTIAL_REVOKED", "TOKEN_INVALID":
		code = 401
	case "READ_ONLY", "NODE_LIMIT":
		code = 403
	case "NOT_FOUND":
		code = 404
	case "REGISTRATION_CONFLICT", "LEASE_LOST", "RESULT_CONFLICT", "REPAIR_UPGRADE_PENDING", "REPAIR_BINDING_CONFLICT":
		code = 409
	case "UNAVAILABLE", "ES_UNCONFIGURED", "ES_KEY_NOT_READY":
		code = 503
	}
	return kerrors.New(code, "AGENT_"+reason, "Agent request rejected")
}

type AgentRegistrationRepository interface {
	RegisterAgent(context.Context, *pb.RegisterRequest) (uint64, error)
}
type AgentRegistration struct {
	Repository             AgentRegistrationRepository
	ConfigSigningPublicKey ed25519.PublicKey
	Now                    func() time.Time
}

func (u *AgentRegistration) Register(ctx context.Context, req *pb.RegisterRequest) (*pb.RegisterResponse, error) {
	if err := agentproto.ValidateRegister(req); err != nil {
		return nil, AgentError("INVALID_REQUEST")
	}
	if u.Repository == nil || len(u.ConfigSigningPublicKey) != ed25519.PublicKeySize {
		return nil, AgentError("UNAVAILABLE")
	}
	id, err := u.Repository.RegisterAgent(ctx, req)
	if err != nil {
		return nil, err
	}
	return &pb.RegisterResponse{NodeId: id, HeartbeatIntervalSeconds: uint32(agentproto.HeartbeatInterval / time.Second), ConfigSigningPublicKey: append([]byte{}, u.ConfigSigningPublicKey...), ServerTime: timestamppb.New(u.Now().UTC())}, nil
}
