package service

import (
	"context"
	"errors"
	"fmt"

	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/pkg/idempotency"
	"cdn-go/pkg/licenseproto"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"google.golang.org/protobuf/encoding/protojson"
)

type clientContextKey struct{}
type ClientContext struct {
	SourceIP       string
	Authentication biz.Authentication
}

func WithClientContext(ctx context.Context, value ClientContext) context.Context {
	return context.WithValue(ctx, clientContextKey{}, value)
}

// ClientService 不记录敏感正文；错误通过注入日志回调报告。 / Never log sensitive bodies; report internal failures through an injected callback.
type ClientService struct {
	client *biz.Client
	report func(error)
}

func NewClientService(c *biz.Client, report func(error)) *ClientService {
	return &ClientService{client: c, report: report}
}
func (s *ClientService) Error(err error) error {
	if err == nil {
		return nil
	}
	var business *kerrors.Error
	if errors.As(err, &business) {
		return business
	}
	switch {
	case errors.Is(err, idempotency.ErrInvalid):
		return kerrors.BadRequest("INVALID_REQUEST", "请求参数无效")
	case errors.Is(err, idempotency.ErrConflict):
		return kerrors.Conflict("IDEMPOTENCY_CONFLICT", "幂等键已用于其他请求")
	case errors.Is(err, idempotency.ErrInProgress):
		return kerrors.Conflict("IDEMPOTENCY_IN_PROGRESS", "请求正在处理")
	case errors.Is(err, licenseproto.ErrInvalid):
		return kerrors.BadRequest(string(licenseproto.ErrInvalid), "请求参数无效")
	case errors.Is(err, licenseproto.ErrSchema):
		return kerrors.BadRequest(string(licenseproto.ErrSchema), "请求参数无效")
	case errors.Is(err, licenseproto.ErrSignature):
		return kerrors.Unauthorized(string(licenseproto.ErrSignature), "实例签名无效")
	case errors.Is(err, licenseproto.ErrTimestamp):
		return kerrors.Unauthorized(string(licenseproto.ErrTimestamp), "请求时间无效")
	case errors.Is(err, licenseproto.ErrReplay):
		return kerrors.Unauthorized(string(licenseproto.ErrReplay), "请求已使用")
	}
	if s.report != nil {
		s.report(err)
	}
	if errors.Is(err, licenseproto.ErrNonceStore) {
		return kerrors.ServiceUnavailable(string(licenseproto.ErrNonceStore), "防重放服务不可用")
	}
	return biz.ClientError("UNAVAILABLE")
}
func (s *ClientService) Authenticate(ctx context.Context, r licenseproto.RequestSignature) (biz.Authentication, error) {
	if s == nil || s.client == nil {
		return biz.Authentication{}, biz.ClientError("UNAVAILABLE")
	}
	a, err := s.client.Authenticate(ctx, r)
	return a, s.Error(err)
}
func (s *ClientService) Activate(ctx context.Context, r *pb.ActivateRequest) (*pb.GrantResponse, error) {
	auth, ok := ctx.Value(clientContextKey{}).(ClientContext)
	if !ok || r == nil {
		return nil, biz.ClientError("INVALID_REQUEST")
	}
	if s.client == nil {
		return nil, biz.ClientError("UNAVAILABLE")
	}
	g, err := s.client.Activate(ctx, biz.ActivateInput{Code: r.ActivationCode, Deployment: r.DeploymentId, MachineCode: r.MachineCode, Version: r.MasterVersion, Credential: r.InstanceCredential, SourceIP: auth.SourceIP})
	if err != nil {
		return nil, s.Error(err)
	}
	return response(g)
}
func (s *ClientService) Check(ctx context.Context, r *pb.CheckRequest) (*pb.GrantResponse, error) {
	auth, ok := ctx.Value(clientContextKey{}).(ClientContext)
	if !ok || r == nil || auth.Authentication.BindingID == 0 {
		return nil, biz.ClientError("INVALID_REQUEST")
	}
	if s.client == nil {
		return nil, biz.ClientError("UNAVAILABLE")
	}
	g, err := s.client.Check(ctx, biz.CheckInput{Authentication: auth.Authentication, Generation: r.BindingGeneration, NodeCount: r.NodeCount, SiteCount: r.SiteCount, MachineCode: r.MachineCode, Version: r.MasterVersion, SourceIP: auth.SourceIP})
	if err != nil {
		return nil, s.Error(err)
	}
	return response(g)
}
func response(g licenseproto.SignedGrant) (*pb.GrantResponse, error) {
	var grant pb.LicenseGrant
	if err := protojson.Unmarshal(g.Grant, &grant); err != nil {
		return nil, fmt.Errorf("convert signed license grant: %w", err)
	}
	return &pb.GrantResponse{Grant: &grant, Signature: g.Signature}, nil
}
