package main

import (
	"os"
	"strings"
	"time"

	"cdn-go/app/license/service/cmd/server/assets"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data"
	"cdn-go/app/license/service/internal/server"
	"cdn-go/app/license/service/internal/service"
	"cdn-go/pkg/licenseproto"
	"github.com/go-kratos/kratos/v2"
	"github.com/redis/go-redis/v9"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
)

func initLicenseAPI(ctx *bootstrap.Context, cfg *conf.Bootstrap, repositories *data.Data) (*kratos.App, func(), error) {
	path := os.Getenv("CDN_LICENSE_SIGNING_KEY_FILE")
	if path == "" {
		path = "/opt/cdn-go/conf/keys/license-signing.pem"
	}
	key, err := licenseproto.LoadSigningKey(path)
	if err != nil {
		return nil, nil, err
	}
	var cidrs []string
	if value := os.Getenv("CDN_LICENSE_TRUSTED_PROXIES"); value != "" {
		cidrs = strings.Split(value, ",")
	}
	source, err := server.NewSourceIPPolicy(cidrs)
	if err != nil {
		clear(key)
		return nil, nil, err
	}
	rc := cfg.GetData().GetRedis()
	redisClient := redis.NewClient(&redis.Options{Addr: rc.GetAddr(), Username: rc.GetUsername(), Password: rc.GetPassword(), DB: int(rc.GetDb()), DialTimeout: 3 * time.Second, ReadTimeout: 3 * time.Second, WriteTimeout: 3 * time.Second, MaxRetries: -1})
	cleanup := func() {
		clear(key)
		if err := redisClient.Close(); err != nil {
			ctx.GetLogger().Error(ctx.Context(), "close license Redis", "error", err)
		}
	}
	client := biz.NewClient(data.NewClientRepo(repositories), func(g licenseproto.Grant) (licenseproto.SignedGrant, error) { return licenseproto.SignGrant(g, key) }, data.NewNonceRepo(redisClient), time.Now)
	clientService := service.NewClientService(client, func(err error) { ctx.GetLogger().Error(ctx.Context(), "license client operation failed", "error", err) })
	httpServer, err := server.NewRestServer(ctx, service.NewHealthService(), assets.Web, server.ClientOptions{Service: clientService, Source: source})
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return bootstrap.NewApp(ctx, httpServer), cleanup, nil
}
