package data

import (
	"fmt"
	"math"

	"cdn-go/app/license/service/internal/biz"
	"cdn-go/pkg/crypto"
)

type SecretStore struct{ keys *crypto.Keyring }

var _ biz.SecretStore = (*SecretStore)(nil)

func NewSecretStore(keys *crypto.Keyring) (*SecretStore, error) {
	if keys == nil {
		return nil, fmt.Errorf("license secrets require encryption keys")
	}
	return &SecretStore{keys: keys}, nil
}

func secretPurpose(ref biz.SecretRef) (string, error) {
	if ref.ID == 0 || ref.ID > math.MaxInt64 {
		return "", biz.InvalidSecretReference()
	}
	switch ref.Purpose {
	case biz.InstanceCredential, biz.AccountTOTP, biz.SettingSecret, biz.OutboxPayload:
		return fmt.Sprintf("cdn-go/license/%s/%d/v1", ref.Purpose, ref.ID), nil
	default:
		return "", biz.InvalidSecretReference()
	}
}

func (s *SecretStore) Encrypt(ref biz.SecretRef, plain []byte) (string, error) {
	purpose, err := secretPurpose(ref)
	if err != nil {
		return "", err
	}
	return s.keys.Seal(purpose, plain)
}

func (s *SecretStore) Decrypt(ref biz.SecretRef, encoded string) ([]byte, error) {
	purpose, err := secretPurpose(ref)
	if err != nil {
		return nil, err
	}
	return s.keys.Open(purpose, encoded)
}
