package biz

import (
	"context"
	"fmt"
)

type RotationKeys interface {
	SecretStore
	ActiveKeyID() string
	UsesActiveKey(string) bool
}

type SecretRecord struct {
	Scope           string
	ID              uint64
	Key             string
	AAD, Ciphertext string
}
type RotationProgress struct {
	TargetKeyID string `json:"targetKeyId"`
	Scope       uint32 `json:"scope"`
	Cursor      uint64 `json:"cursor"`
	CursorKey   string `json:"cursorKey,omitempty"`
	Scanned     uint64 `json:"scanned"`
	Rewritten   uint64 `json:"rewritten"`
	Verifying   bool   `json:"verifying"`
	Complete    bool   `json:"complete"`
}

// SecretMetadataError never formats cryptographic input or a driver error. / M2-08 失败只报告定位元数据。
type SecretMetadataError struct {
	Scope string
	ID    uint64
	Key   string
	Code  string
}

func (e *SecretMetadataError) Error() string {
	if e.Key != "" {
		return fmt.Sprintf("secret maintenance %s: scope=%s key=%s", e.Code, e.Scope, e.Key)
	}
	return fmt.Sprintf("secret maintenance %s: scope=%s id=%d", e.Code, e.Scope, e.ID)
}

type SecretRotationRepository interface {
	Batch(context.Context, string, int, func(SecretRecord) (string, error)) (RotationProgress, error)
	Status(context.Context) (RotationProgress, error)
}
type SecretRotationUsecase struct {
	Repository SecretRotationRepository
	Keys       RotationKeys
}

func (u SecretRotationUsecase) Reencrypt(ctx context.Context, batchSize, maxBatches int) (p RotationProgress, err error) {
	if u.Keys == nil || u.Keys.ActiveKeyID() == "" || u.Repository == nil || batchSize < 1 || batchSize > 1000 || maxBatches < 0 {
		return p, fmt.Errorf("secret rotation requires keys, a repository and a batch size from 1 to 1000")
	}
	for batch := 0; maxBatches == 0 || batch < maxBatches; batch++ {
		if err = ctx.Err(); err != nil {
			return p, err
		}
		p, err = u.Repository.Batch(ctx, u.Keys.ActiveKeyID(), batchSize, u.reencrypt)
		if err != nil || p.Complete {
			return p, err
		}
	}
	return p, nil
}

func (u SecretRotationUsecase) reencrypt(row SecretRecord) (string, error) {
	plain, err := u.Keys.Open(row.AAD, row.Ciphertext)
	defer clear(plain)
	if err != nil {
		return "", &SecretMetadataError{Scope: row.Scope, ID: row.ID, Key: row.Key, Code: "INVALID_CIPHERTEXT"}
	}
	if u.Keys.UsesActiveKey(row.Ciphertext) {
		return row.Ciphertext, nil
	}
	sealed, err := u.Keys.Seal(row.AAD, plain)
	if err != nil {
		return "", &SecretMetadataError{Scope: row.Scope, ID: row.ID, Key: row.Key, Code: "ENCRYPTION_FAILED"}
	}
	return sealed, nil
}
