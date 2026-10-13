package biz

import (
	"context"
	"math"
	"time"

	"cdn-go/pkg/licenseproto"
)

// Authentication 在解析正文前产生，业务事务再核对绑定与凭据，防止认证后解绑竞态。 / Recheck authenticated binding and key in the transaction to prevent revocation races.
type Authentication struct {
	BindingID, LicenseID       uint64
	Deployment, CredentialHash string
}

func (c *Client) Authenticate(ctx context.Context, r licenseproto.RequestSignature) (Authentication, error) {
	if _, err := licenseproto.RequestSigningInput(r); err != nil {
		return Authentication{}, err
	}
	b, err := c.repo.FindBinding(ctx, r.Deployment)
	if err != nil {
		return Authentication{}, err
	}
	if b == nil || b.Released || b.Ciphertext == "" {
		return Authentication{}, ClientError("BINDING_NOT_FOUND")
	}
	key, err := c.repo.Secrets().Decrypt(SecretRef{Purpose: InstanceCredential, ID: b.ID}, b.Ciphertext)
	if err != nil {
		return Authentication{}, err
	}
	defer clear(key)
	if digest(key) != b.CredentialHash {
		return Authentication{}, ClientError("UNAVAILABLE")
	}
	if err = licenseproto.VerifyRequest(ctx, r, b.Deployment, key, c.now(), c.nonces); err != nil {
		return Authentication{}, err
	}
	return Authentication{BindingID: b.ID, LicenseID: b.LicenseID, Deployment: b.Deployment, CredentialHash: b.CredentialHash}, nil
}

type CheckInput struct {
	Authentication                   Authentication
	Generation, NodeCount, SiteCount uint64
	MachineCode, Version, SourceIP   string
}

// U-014：单代/跨代追赶均允许，未来代次与零拒绝。 / Allow authenticated catch-up, never future or zero generations.
func validateGeneration(request, current uint64) error {
	if request == 0 || request > current {
		return ClientError("BINDING_GENERATION_MISMATCH")
	}
	return nil
}
func (c *Client) Check(ctx context.Context, in CheckInput) (licenseproto.SignedGrant, error) {
	var result licenseproto.SignedGrant
	machine, err := licenseproto.HashMachineCode(in.MachineCode)
	if err != nil {
		return result, ClientError("INVALID_REQUEST")
	}
	if in.Version == "" || len(in.Version) > 128 || in.NodeCount > math.MaxInt64 || in.SiteCount > math.MaxInt64 {
		return result, ClientError("INVALID_REQUEST")
	}
	var rejected error
	err = c.repo.Transaction(ctx, in.Authentication.LicenseID, func(tx ClientTx) error {
		l := tx.License()
		now := c.now().UTC().Truncate(time.Second)
		b, err := tx.Binding(ctx, in.Authentication.Deployment)
		if err != nil {
			return err
		}
		if b == nil || b.Released || b.ID != in.Authentication.BindingID || b.LicenseID != in.Authentication.LicenseID || b.CredentialHash != in.Authentication.CredentialHash {
			return ClientError("BINDING_NOT_FOUND")
		}
		if b.Generation != l.Generation {
			return ClientError("UNAVAILABLE")
		}
		rejected = allowed(l, b, in.SourceIP, machine, now)
		if rejected == nil {
			rejected = validateGeneration(in.Generation, b.Generation)
		}
		outcome := "OK"
		if rejected != nil {
			outcome = reason(rejected)
		} else {
			if b.PendingIP != "" {
				b.IP = b.PendingIP
				b.PendingIP = ""
			}
			b.MachineHash = machine
			result, err = c.grant(l, b, now)
			if err != nil {
				return err
			}
			if err = tx.SaveBinding(ctx, b, now); err != nil {
				return err
			}
		}
		return tx.RecordCheck(ctx, CheckEvent{LicenseID: l.ID, BindingID: b.ID, SourceIP: in.SourceIP, Version: in.Version, NodeCount: in.NodeCount, SiteCount: in.SiteCount, Result: outcome})
	})
	if err != nil {
		return licenseproto.SignedGrant{}, err
	}
	if rejected != nil {
		return licenseproto.SignedGrant{}, rejected
	}
	return result, nil
}
