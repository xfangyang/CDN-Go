package biz

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/pkg/licenseproto"
	kerrors "github.com/go-kratos/kratos/v2/errors"
)

type LicenseState struct {
	ID                                             uint64
	CustomerName, Status                           string
	DurationDays, NodeLimit, GraceDays, LeaseHours int32
	Features                                       []string
	ValidFrom, ExpiresAt                           *time.Time
	Generation                                     uint64
}
type BindingState struct {
	ID, LicenseID, Generation                                          uint64
	Deployment, IP, PendingIP, MachineHash, CredentialHash, Ciphertext string
	Released                                                           bool
}
type ActivationState struct {
	ID, LicenseID, Generation, BindingID uint64
	Purpose, RequestHash                 string
	ExpiresAt                            time.Time
	Consumed, Revoked                    bool
	Result                               []byte
}
type CheckEvent struct {
	LicenseID, BindingID, NodeCount, SiteCount uint64
	SourceIP, Version, Result                  string
}

// ClientTx 的全部方法共享授权行锁和数据库事务。 / All methods share the license row lock and transaction.
type ClientTx interface {
	License() *LicenseState
	Code(context.Context, string) (*ActivationState, error)
	Binding(context.Context, string) (*BindingState, error)
	SaveLicense(context.Context, *LicenseState) error
	CreateBinding(context.Context, *BindingState, []byte) error
	SaveBinding(context.Context, *BindingState, time.Time) error
	ConsumeCode(context.Context, *ActivationState, time.Time) error
	RecordCheck(context.Context, CheckEvent) error
}
type ClientRepository interface {
	ActivationLicense(context.Context, string) (uint64, error)
	FindBinding(context.Context, string) (*BindingState, error)
	Transaction(context.Context, uint64, func(ClientTx) error) error
	Secrets() SecretStore
}
type GrantSigner func(licenseproto.Grant) (licenseproto.SignedGrant, error)
type Client struct {
	repo   ClientRepository
	signer GrantSigner
	nonces licenseproto.NonceStore
	now    func() time.Time
}

func NewClient(repo ClientRepository, signer GrantSigner, nonces licenseproto.NonceStore, now func() time.Time) *Client {
	return &Client{repo: repo, signer: signer, nonces: nonces, now: now}
}

// ClientError 固定外部 reason，同时沿用 proto 中定义的错误集合。 / Stable wire reasons from the declared proto error set.
func ClientError(reason string) error {
	code := 400
	switch reason {
	case "SUSPENDED", "REVOKED", "IP_MISMATCH", "MACHINE_MISMATCH", "EXPIRED", "HTTPS_REQUIRED":
		code = 403
	case "ACTIVATION_CODE_INVALID", "BINDING_NOT_FOUND":
		code = 401
	case "BINDING_CONFLICT", "BINDING_GENERATION_MISMATCH":
		code = 409
	case "UNAVAILABLE":
		code = 503
	}
	if _, ok := pb.LicenseErrorReason_value["LICENSE_ERROR_REASON_"+reason]; !ok {
		return kerrors.InternalServer("LICENSE_INTERNAL", "授权服务内部错误")
	}
	return kerrors.New(code, reason, "授权请求未通过校验")
}
func digest(value []byte) string { h := sha256.Sum256(value); return hex.EncodeToString(h[:]) }
func allowed(l *LicenseState, b *BindingState, ip, machine string, now time.Time) error {
	if l.Status == "SUSPENDED" {
		return ClientError("SUSPENDED")
	}
	if l.Status == "REVOKED" {
		return ClientError("REVOKED")
	}
	if l.Status != "ACTIVE" {
		return ClientError("UNAVAILABLE")
	}
	if b != nil {
		target := b.IP
		if b.PendingIP != "" {
			target = b.PendingIP
		}
		if target != ip {
			return ClientError("IP_MISMATCH")
		}
		if b.MachineHash != "" && b.MachineHash != machine {
			return ClientError("MACHINE_MISMATCH")
		}
	}
	if l.ExpiresAt != nil && !now.Before(l.ExpiresAt.AddDate(0, 0, int(l.GraceDays))) {
		return ClientError("EXPIRED")
	}
	return nil
}
func (c *Client) grant(l *LicenseState, b *BindingState, now time.Time) (licenseproto.SignedGrant, error) {
	if l.ValidFrom == nil || l.ExpiresAt == nil || c.signer == nil {
		return licenseproto.SignedGrant{}, ClientError("UNAVAILABLE")
	}
	features := append([]string{}, l.Features...)
	return c.signer(licenseproto.Grant{Schema: "v1", LicenseID: l.ID, CustomerName: l.CustomerName, DeploymentID: b.Deployment, BoundIP: b.IP, MachineCodeHash: b.MachineHash, NodeLimit: l.NodeLimit, Features: features, ValidFrom: l.ValidFrom.UTC().Format(time.RFC3339), ExpiresAt: l.ExpiresAt.UTC().Format(time.RFC3339), GraceDays: l.GraceDays, OfflineLeaseUntil: now.Add(time.Duration(l.LeaseHours) * time.Hour).Format(time.RFC3339), IssuedAt: now.Format(time.RFC3339), BindingGeneration: b.Generation})
}
func normalizeCode(code string) (string, error) {
	if len(code) == 29 {
		parts := strings.Split(code, "-")
		if len(parts) != 6 {
			return "", ClientError("INVALID_REQUEST")
		}
		for _, p := range parts {
			if len(p) != 4 {
				return "", ClientError("INVALID_REQUEST")
			}
		}
		code = strings.Join(parts, "")
	}
	if len(code) != 24 {
		return "", ClientError("INVALID_REQUEST")
	}
	for _, c := range code {
		if (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			return "", ClientError("INVALID_REQUEST")
		}
	}
	return code, nil
}

func reason(err error) string { return kerrors.FromError(err).Reason }
