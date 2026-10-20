package data

import (
	cdnConf "cdn-go/api/gen/go/cdn/conf/v1"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/tx7do/go-utils/captcha"
	"github.com/tx7do/go-utils/password"

	klog "github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	redisClient "github.com/tx7do/kratos-bootstrap/cache/redis"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"

	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"

	"cdn-go/pkg/appconfig"
	"cdn-go/pkg/oss"
	"cdn-go/pkg/serviceid"
)

func NewClientType() authenticationV1.ClientType {
	return authenticationV1.ClientType_admin
}

// NewRedisClient 创建Redis客户端
func NewRedisClient(ctx *bootstrap.Context) (*redis.Client, func(), error) {
	cfg := ctx.GetConfig()
	if cfg == nil {
		return nil, func() {}, nil
	}

	// 在读取连接字段前覆盖本次副本，不依赖装配阶段的临时配置。 / Override the consumed clone before reading connection fields.
	appconfig.ApplyEnvironment(cfg, "CDN_MASTER")
	l := ctx.NewLoggerHelper("redis/data/admin-service")

	cli := redisClient.NewClient(cfg.Data, klog.NewHelper(bLogger.AsKratosLogger(l)))

	return cli, func() {
		if err := cli.Close(); err != nil {
			l.Error(ctx.Context(), err.Error())
		}
	}, nil
}

// NewFileStore uses the application custom configuration loaded before wiring.
func NewFileStore(ctx *bootstrap.Context) (oss.Store, func(), error) {
	rootDir := oss.DefaultRootDir
	if value, ok := ctx.GetCustomConfig("storage"); ok {
		cfg, valid := value.(*cdnConf.StorageConfig)
		if !valid {
			return nil, nil, fmt.Errorf("invalid storage configuration type")
		}
		if cfg.GetStorage().GetRootDir() != "" {
			rootDir = cfg.GetStorage().GetRootDir()
		}
	}
	signer, err := appconfig.MasterFileURLSigner()
	if err != nil {
		return nil, nil, err
	}
	store, err := oss.NewLocalStore(rootDir, signer)
	if err != nil {
		return nil, nil, err
	}
	return store, func() {
		if err := store.Close(); err != nil {
			ctx.GetLogger().Error(ctx.Context(), "close local file store failed", "error", err)
		}
	}, nil
}

func NewPasswordCrypto() password.Crypto {
	crypto, err := password.CreateCrypto("bcrypt")
	if err != nil {
		panic(err)
	}
	return crypto
}

func NewCaptcha(rdb *redis.Client) *captcha.Captcha {
	return newPortalCaptcha(rdb, serviceid.ProjectName+":captcha")
}

func NewUserCaptcha(rdb *redis.Client) *captcha.Captcha {
	return newPortalCaptcha(rdb, serviceid.ProjectName+":user:captcha")
}

func newPortalCaptcha(rdb *redis.Client, prefix string) *captcha.Captcha {
	captchaInstance := captcha.NewCaptcha(rdb,
		captcha.WithDriverType(captcha.DriverString),
		captcha.WithExpire(10*time.Minute),
		captcha.WithKeyPrefix(prefix),
		captcha.WithStringCount(6),
		captcha.WithStringSource("ABCDEFGHJKLMNPQRSTUVWXYZ23456789"),
	)
	return captchaInstance
}
