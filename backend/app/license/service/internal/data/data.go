package data

import (
	"fmt"

	"cdn-go/app/license/service/internal/data/ent"
	_ "cdn-go/app/license/service/internal/data/ent/runtime"
	"cdn-go/pkg/crypto"
	"entgo.io/ent/dialect/sql"
)

// Data 仅封装已检查迁移的授权库，不自动建表、不播种账号。 / Data wraps the migration-checked license database without schema creation or account seeds.
type Data struct {
	Client  *ent.Client
	secrets *SecretStore
}

func New(driver *sql.Driver, keys *crypto.Keyring) (*Data, error) {
	if driver == nil || keys == nil {
		return nil, fmt.Errorf("license data requires a database and encryption keyring")
	}
	secrets, err := NewSecretStore(keys)
	if err != nil {
		return nil, err
	}
	return &Data{Client: ent.NewClient(ent.Driver(driver)), secrets: secrets}, nil
}

func (d *Data) Close() error { return d.Client.Close() }
