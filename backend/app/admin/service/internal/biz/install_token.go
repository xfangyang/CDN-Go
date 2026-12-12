package biz

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/pkg/nodeartifacts"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"time"
)

const DefaultInstallTokenTTL = 24 * time.Hour

func InstallTokenHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// R-NODE-06/U-033/U-038: issuance never consumes a token or creates a counted node.
func InstallTokenUsable(expires time.Time, consumed *time.Time, now time.Time) bool {
	return consumed == nil && now.Before(expires)
}
func NodeAgentCredentialAAD(nodeID uint64) string { return fmt.Sprintf("master:node-agent:%d", nodeID) }

type InstallTokenRepository interface {
	Issue(context.Context, uint64, uint64, string, nodeartifacts.Release, time.Time, time.Time) (*pb.InstallToken, error)
}
type InstallTokenUsecase struct {
	Repository InstallTokenRepository
	Catalog    *nodeartifacts.Catalog
	License    LicenseChecker
	TTL        time.Duration
	Now        func() time.Time
	// M3-10: recheck deployment trust at listing and issuance; never persist secrets here.
	Bootstrap func() (*pb.NodeInstallationBootstrap, string)
}

func (u *InstallTokenUsecase) Installation() (*pb.NodeInstallationBootstrap, string) {
	if u.Bootstrap == nil {
		return nil, "INSTALLATION_NOT_READY"
	}
	return u.Bootstrap()
}

func (u *InstallTokenUsecase) Issue(ctx context.Context, actor uint64, req *pb.IssueInstallTokenRequest) (*pb.IssueInstallTokenResponse, error) {
	if err := GuardBusiness(ctx, u.License); err != nil {
		return nil, err
	}
	if req == nil || !ValidNodeID(req.AreaId) || actor == 0 || u.TTL <= 0 {
		return nil, NodeError("INVALID_REQUEST")
	}
	release, err := u.Catalog.Get(req.ReleaseVersion)
	if err != nil {
		return nil, NodeError("ARTIFACTS_UNAVAILABLE")
	}
	raw := make([]byte, 32)
	if _, err = rand.Read(raw); err != nil {
		return nil, err
	}
	defer clear(raw)
	token := base64.RawURLEncoding.EncodeToString(raw)
	now := u.Now().UTC()
	result, err := u.Repository.Issue(ctx, actor, req.AreaId, InstallTokenHash(token), release, now, now.Add(u.TTL))
	if err != nil {
		return nil, err
	}
	bootstrap, reason := u.Installation()
	return &pb.IssueInstallTokenResponse{Data: result, Token: token, InstallationReady: bootstrap != nil && reason == "", Reason: reason, Bootstrap: bootstrap}, nil
}
