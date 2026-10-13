package biz

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"math"
	"net/netip"
	"time"

	"cdn-go/pkg/licenseproto"
	"github.com/google/uuid"
)

type ActivateInput struct{ Code, Deployment, MachineCode, Version, Credential, SourceIP string }

func (c *Client) Activate(ctx context.Context, in ActivateInput) (licenseproto.SignedGrant, error) {
	var result licenseproto.SignedGrant
	code, err := normalizeCode(in.Code)
	if err != nil {
		return result, err
	}
	id, err := uuid.Parse(in.Deployment)
	if err != nil || id == uuid.Nil || id.String() != in.Deployment {
		return result, ClientError("INVALID_REQUEST")
	}
	ip, err := netip.ParseAddr(in.SourceIP)
	if err != nil || ip.Zone() != "" {
		return result, ClientError("INVALID_REQUEST")
	}
	in.SourceIP = ip.Unmap().String()
	machine, err := licenseproto.HashMachineCode(in.MachineCode)
	if err != nil {
		return result, ClientError("INVALID_REQUEST")
	}
	credential, err := base64.RawURLEncoding.Strict().DecodeString(in.Credential)
	if err != nil || len(credential) != licenseproto.CredentialBytes || base64.RawURLEncoding.EncodeToString(credential) != in.Credential {
		return result, ClientError("INVALID_REQUEST")
	}
	defer clear(credential)
	if in.Version == "" || len(in.Version) > 128 {
		return result, ClientError("INVALID_REQUEST")
	}
	codeHash := digest([]byte(code))
	credentialHash := digest(credential)
	fingerprint, err := json.Marshal([]string{"v1", codeHash, in.Deployment, machine, credentialHash, in.SourceIP})
	if err != nil {
		return result, err
	}
	requestHash := digest(fingerprint)
	licenseID, err := c.repo.ActivationLicense(ctx, codeHash)
	if err != nil {
		return result, err
	}
	err = c.repo.Transaction(ctx, licenseID, func(tx ClientTx) error {
		l := tx.License()
		now := c.now().UTC().Truncate(time.Second)
		a, err := tx.Code(ctx, codeHash)
		if err != nil {
			return err
		}
		if a.Revoked {
			return ClientError("ACTIVATION_CODE_INVALID")
		}
		b, err := tx.Binding(ctx, in.Deployment)
		if err != nil {
			return err
		}
		if a.Consumed {
			if a.RequestHash != requestHash || b == nil || b.ID != a.BindingID || b.LicenseID != l.ID || b.Released || b.Generation != a.Generation || b.CredentialHash != credentialHash {
				return ClientError("ACTIVATION_CODE_INVALID")
			}
			if err = allowed(l, b, in.SourceIP, machine, now); err != nil {
				return err
			}
			result, err = licenseproto.DecodeSignedGrant(a.Result)
			return err
		}
		if !now.Before(a.ExpiresAt) {
			return ClientError("ACTIVATION_CODE_INVALID")
		}
		if err = allowed(l, nil, in.SourceIP, machine, now); err != nil {
			return err
		}
		if b != nil {
			return ClientError("BINDING_CONFLICT")
		}
		if l.Generation == math.MaxInt64 || a.Generation != l.Generation+1 {
			return ClientError("ACTIVATION_CODE_INVALID")
		}
		switch a.Purpose {
		case "INITIAL":
			if l.ValidFrom != nil {
				return ClientError("BINDING_CONFLICT")
			}
			start := now
			end := now.AddDate(0, 0, int(l.DurationDays))
			if end.Year() > 9999 {
				return ClientError("INVALID_REQUEST")
			}
			l.ValidFrom = &start
			l.ExpiresAt = &end
		case "REBIND":
			if l.ValidFrom == nil || l.ExpiresAt == nil {
				return ClientError("ACTIVATION_CODE_INVALID")
			}
		default:
			return ClientError("ACTIVATION_CODE_INVALID")
		}
		l.Generation = a.Generation
		b = &BindingState{LicenseID: l.ID, Generation: a.Generation, Deployment: in.Deployment, IP: in.SourceIP, MachineHash: machine, CredentialHash: credentialHash}
		if err = tx.CreateBinding(ctx, b, credential); err != nil {
			return err
		}
		if err = tx.SaveLicense(ctx, l); err != nil {
			return err
		}
		result, err = c.grant(l, b, now)
		if err != nil {
			return err
		}
		encoded, err := json.Marshal(result)
		if err != nil {
			return err
		}
		a.BindingID = b.ID
		a.RequestHash = requestHash
		a.Result = encoded
		return tx.ConsumeCode(ctx, a, now)
	})
	if err != nil {
		return licenseproto.SignedGrant{}, err
	}
	return result, nil
}
