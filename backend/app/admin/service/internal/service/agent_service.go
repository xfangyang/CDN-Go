package service

import (
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/pkg/agentproto"
	"cdn-go/pkg/nodeartifacts"
	"context"
	"errors"
	"time"

	"google.golang.org/protobuf/types/known/emptypb"
)

type AgentArtifacts interface {
	OpenArtifact(context.Context, uint64, string, string) (*nodeartifacts.Download, error)
}
type AgentESKeys interface {
	Credential(context.Context, uint64) (*pb.ESCredentialResponse, error)
}

// AgentBans records the bans a node reports. / M7-07
type AgentBans interface {
	Ingest(context.Context, uint64, []*pb.BanEvent) (uint32, error)
}
type AgentService struct {
	pb.UnimplementedAgentServiceServer
	Registration         *biz.AgentRegistration
	Heartbeats           *biz.AgentHeartbeat
	UsageReports         *biz.Usage
	Bans                 AgentBans
	Tasks                *biz.NodeTasks
	ESKeys               AgentESKeys
	Runtime              biz.AgentRuntimeRepository
	Nonces               agentproto.NonceStore
	Artifacts            AgentArtifacts
	InstallationBindings interface {
		InstallationMetadata(context.Context, uint64, string) ([]nodeartifacts.Binding, bool, error)
	}
	Upgrades       biz.NodeUpgradeRepository
	Configurations biz.ConfigRepository
	Now            func() time.Time
	Report         func(error)
}
type agentIdentityKey struct{}

func (s *AgentService) UpgradeStatus(ctx context.Context, q *pb.UpgradeStatusRequest) (*pb.UpgradeStatusResponse, error) {
	id, e := agentNode(ctx)
	if e != nil {
		return nil, e
	}
	if s.Upgrades == nil {
		return nil, biz.AgentError("UNAVAILABLE")
	}
	return s.Upgrades.Report(ctx, id, q)
}

func (s *AgentService) Authenticate(ctx context.Context, request agentproto.Request) (context.Context, error) {
	if s == nil || s.Runtime == nil || s.Nonces == nil {
		return nil, biz.AgentError("UNAVAILABLE")
	}
	credential, err := s.Runtime.Credential(ctx, request.NodeID)
	if err != nil {
		return nil, err
	}
	defer clear(credential)
	if err = agentproto.Verify(ctx, request, credential, s.Now().UTC(), s.Nonces); err != nil {
		if errors.Is(err, agentproto.ErrNonceStore) {
			if s.Report != nil {
				s.Report(err)
			}
			return nil, biz.AgentError("UNAVAILABLE")
		}
		return nil, biz.AgentError("AUTHENTICATION_FAILED")
	}
	return context.WithValue(ctx, agentIdentityKey{}, request.NodeID), nil
}
func agentNode(ctx context.Context) (uint64, error) {
	id, _ := ctx.Value(agentIdentityKey{}).(uint64)
	if id == 0 {
		return 0, biz.AgentError("AUTHENTICATION_FAILED")
	}
	return id, nil
}
func (s *AgentService) Register(ctx context.Context, r *pb.RegisterRequest) (*pb.RegisterResponse, error) {
	if s == nil || s.Registration == nil {
		return nil, biz.AgentError("UNAVAILABLE")
	}
	return s.Registration.Register(ctx, r)
}
func (s *AgentService) Heartbeat(ctx context.Context, r *pb.HeartbeatRequest) (*pb.HeartbeatResponse, error) {
	id, err := agentNode(ctx)
	if err != nil {
		return nil, err
	}
	return s.Heartbeats.Heartbeat(ctx, id, r)
}
func (s *AgentService) Usage(ctx context.Context, r *pb.UsageRequest) (*pb.UsageResponse, error) {
	id, err := agentNode(ctx)
	if err != nil {
		return nil, err
	}
	if s.UsageReports == nil {
		return nil, biz.AgentError("UNAVAILABLE")
	}
	return s.UsageReports.Report(ctx, id, r)
}
func (s *AgentService) Events(ctx context.Context, r *pb.EventsRequest) (*pb.EventsResponse, error) {
	id, err := agentNode(ctx)
	if err != nil {
		return nil, err
	}
	if s.Bans == nil {
		return nil, biz.AgentError("UNAVAILABLE")
	}
	if r == nil || len(r.Bans) > biz.MaxBanEvents {
		return nil, biz.AgentError("INVALID_REQUEST")
	}
	accepted, err := s.Bans.Ingest(ctx, id, r.Bans)
	if err != nil {
		return nil, err
	}
	return &pb.EventsResponse{Accepted: accepted}, nil
}
func (s *AgentService) PollTasks(ctx context.Context, r *pb.PollTasksRequest) (*pb.PollTasksResponse, error) {
	id, err := agentNode(ctx)
	if err != nil {
		return nil, err
	}
	return s.Tasks.Poll(ctx, id, r)
}
func (s *AgentService) TaskResult(ctx context.Context, r *pb.TaskResultRequest) (*emptypb.Empty, error) {
	id, err := agentNode(ctx)
	if err != nil {
		return nil, err
	}
	if err = s.Tasks.Result(ctx, id, r); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}
func (s *AgentService) OpenArtifact(ctx context.Context, token, name string) (*nodeartifacts.Download, error) {
	if s == nil || s.Artifacts == nil {
		return nil, biz.AgentError("UNAVAILABLE")
	}
	var id uint64
	if token == "" {
		var err error
		id, err = agentNode(ctx)
		if err != nil {
			return nil, err
		}
	}
	return s.Artifacts.OpenArtifact(ctx, id, token, name)
}

func (s *AgentService) DownloadConfig(ctx context.Context, version uint64) (*biz.ConfigDownload, error) {
	id, e := agentNode(ctx)
	if e != nil {
		return nil, e
	}
	if s.Configurations == nil {
		return nil, biz.AgentError("UNAVAILABLE")
	}
	return s.Configurations.Download(ctx, id, version)
}
func (s *AgentService) ConfigResult(ctx context.Context, req *pb.ConfigResultRequest) (*emptypb.Empty, error) {
	id, e := agentNode(ctx)
	if e != nil {
		return nil, e
	}
	if s.Configurations == nil {
		return nil, biz.AgentError("UNAVAILABLE")
	}
	if e = s.Configurations.Result(ctx, id, req); e != nil {
		return nil, e
	}
	return &emptypb.Empty{}, nil
}

func (s *AgentService) ESCredential(ctx context.Context, _ *pb.ESCredentialRequest) (*pb.ESCredentialResponse, error) {
	id, err := agentNode(ctx)
	if err != nil {
		return nil, err
	}
	if s.ESKeys == nil {
		return nil, biz.AgentError("UNAVAILABLE")
	}
	return s.ESKeys.Credential(ctx, id)
}

// InstallationMetadata uses the same token/HMAC boundary as artifact reads. / U-038/U-050。
func (s *AgentService) InstallationMetadata(ctx context.Context, token string) (*pb.InstallationResponse, error) {
	if s.InstallationBindings == nil {
		return nil, biz.AgentError("UNAVAILABLE")
	}
	var id uint64
	if token == "" {
		var e error
		id, e = agentNode(ctx)
		if e != nil {
			return nil, e
		}
	}
	bindings, pending, e := s.InstallationBindings.InstallationMetadata(ctx, id, token)
	if e != nil {
		return nil, e
	}
	response := &pb.InstallationResponse{UpgradePending: pending}
	for _, b := range bindings {
		response.Components = append(response.Components, &pb.InstallationComponent{Component: b.Component, Version: b.Version, ManifestSha256: b.ManifestSHA256, Name: b.File.Name, Sha256: b.File.SHA256, Size: uint64(b.File.Size), Manifest: b.Signed.Manifest, Signature: b.Signed.Signature})
	}
	return response, nil
}

func (s *AgentService) Installation(ctx context.Context, _ *pb.InstallationRequest) (*pb.InstallationResponse, error) {
	return s.InstallationMetadata(ctx, "")
}
