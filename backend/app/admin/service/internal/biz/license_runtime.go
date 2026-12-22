package biz

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	clientpb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/pkg/licenseproto"
	"context"
	"encoding/base64"
	"time"
)

type LicenseAttempt struct {
	Revision, Generation uint64
	Deployment           string
	Credential           []byte
	// Nodes and Sites are the current usage reported with each periodic check.
	Nodes, Sites uint64
}
type LicenseRepository interface {
	Begin(context.Context) (LicenseAttempt, error)
	Accept(context.Context, LicenseAttempt, string, licenseproto.SignedGrant, error) error
	Status(context.Context) (*pb.MasterLicenseStatus, error)
}
type LicenseRemote interface {
	Activate(context.Context, *clientpb.ActivateRequest) (licenseproto.SignedGrant, error)
	Check(context.Context, string, []byte, *clientpb.CheckRequest) (licenseproto.SignedGrant, error)
}
type LicenseUsecase struct {
	Repository LicenseRepository
	Remote     LicenseRemote
	Machine    func() (string, error)
	Version    string
}

// Contact persists the instance before any request and fences late responses. / R-LIC-01/03：先保存身份，后发请求。
func (u *LicenseUsecase) Contact(ctx context.Context, code string, activate bool) (*pb.MasterLicenseStatus, error) {
	action := "check"
	if activate {
		action = "activate"
		if code == "" || len(code) > 128 {
			return nil, CustomerError("INVALID_REQUEST")
		}
	}
	a, err := u.Repository.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer clear(a.Credential)
	if !activate && a.Generation == 0 {
		return u.Repository.Status(ctx)
	}
	machine, err := u.Machine()
	var signed licenseproto.SignedGrant
	if err == nil {
		if activate {
			signed, err = u.Remote.Activate(ctx, &clientpb.ActivateRequest{ActivationCode: code, DeploymentId: a.Deployment, MachineCode: machine, InstanceCredential: base64.RawURLEncoding.EncodeToString(a.Credential), MasterVersion: u.Version})
		} else if a.Generation == 0 {
			return u.Repository.Status(ctx)
		} else {
			signed, err = u.Remote.Check(ctx, a.Deployment, a.Credential, &clientpb.CheckRequest{BindingGeneration: a.Generation, MachineCode: machine, MasterVersion: u.Version, NodeCount: a.Nodes, SiteCount: a.Sites})
		}
	}
	// Persist even if the HTTP caller disconnects; timeout bounds the detached work.
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if saveErr := u.Repository.Accept(saveCtx, a, action, signed, err); saveErr != nil {
		return nil, saveErr
	}
	if err != nil {
		return nil, err
	}
	return u.Repository.Status(ctx)
}
