package biz

import (
	"cdn-go/pkg/idempotency"
	"context"
)

// SecretStore 强制加密边界，仓储写入敏感字段之前必须调用。 / SecretStore is the mandatory encryption boundary before sensitive persistence.
type SecretStore interface {
	Encrypt(SecretRef, []byte) (string, error)
	Decrypt(SecretRef, string) ([]byte, error)
}

// TransactionRepositories 只在回调事务内有效，后续业务仓储在此扩展。 / These repositories exist only for the enclosing transaction callback.
type TransactionRepositories interface {
	Idempotency() idempotency.Repository
	Secrets() SecretStore
}

type UnitOfWork interface {
	WithinTransaction(context.Context, func(TransactionRepositories) error) error
}
