package main

import (
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/pkg/appconfig"
	"cdn-go/pkg/crypto"
	"github.com/redis/go-redis/v9"
	entCrud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
)

// infrastructure 只共享数据库和缓存，不构造门户或后台 worker。 / Share persistence only, without portal or worker construction.
type infrastructure struct {
	ent     *entCrud.EntClient[*ent.Client]
	redis   *redis.Client
	secrets *crypto.Keyring
}

func newInfrastructure(ctx *bootstrap.Context) (*infrastructure, func(), error) {
	secrets, err := appconfig.MasterKeyring()
	if err != nil {
		return nil, nil, err
	}
	entClient, closeEnt, err := data.NewEntClient(ctx)
	if err != nil {
		return nil, nil, err
	}
	redisClient, closeRedis, err := data.NewRedisClient(ctx)
	if err != nil {
		closeEnt()
		return nil, nil, err
	}
	if err = data.NewSecretRotationRepo(entClient.Client(), redisClient, "postgres").ValidateStoredSecrets(ctx.Context(), secrets); err != nil {
		closeRedis()
		closeEnt()
		return nil, nil, err
	}
	return &infrastructure{ent: entClient, redis: redisClient, secrets: secrets}, func() { closeRedis(); closeEnt() }, nil
}
