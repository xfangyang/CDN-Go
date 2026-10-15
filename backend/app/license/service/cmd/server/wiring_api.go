package main

import (
	"context"
	"os"
	"strings"
	"time"

	"cdn-go/app/license/service/cmd/server/assets"
	"cdn-go/app/license/service/internal/auth"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data"
	"cdn-go/app/license/service/internal/server"
	"cdn-go/app/license/service/internal/service"
	"cdn-go/pkg/authorizer"
	"cdn-go/pkg/licenseproto"
	"github.com/go-kratos/kratos/v2"
	"github.com/redis/go-redis/v9"
	"github.com/tx7do/go-utils/captcha"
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
	adminRepo := data.NewAdminRepo(repositories)
	registry, err := server.FullRouteRegistry()
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	passwordFile := os.Getenv("CDN_LICENSE_INITIAL_ADMIN_FILE")
	if passwordFile == "" {
		passwordFile = "/opt/cdn-go/conf/initial-license-admin.txt"
	}
	sessionKey, err := adminRepo.Initialize(ctx.Context(), registry, passwordFile)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	defer clear(sessionKey)
	syncAPIs := func(c context.Context) error { return adminRepo.SyncBindings(c, registry, assets.OpenAPI) }
	if err = syncAPIs(ctx.Context()); err != nil {
		cleanup()
		return nil, nil, err
	}
	if err = adminRepo.SyncMenus(ctx.Context()); err != nil {
		cleanup()
		return nil, nil, err
	}
	if cfg.Authz == nil {
		cfg.Authz = &conf.Authorization{Type: "casbin"}
	} else if cfg.Authz.Type == "" {
		cfg.Authz.Type = "casbin"
	}
	authctx := bootstrap.NewContextWithParam(ctx.Context(), nil, cfg, ctx.GetLogger())
	enforcer, err := authorizer.NewAuthorizer(authctx, adminRepo)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	if err = enforcer.ResetPolicies(ctx.Context()); err != nil {
		enforcer.Close()
		cleanup()
		return nil, nil, err
	}
	cache := data.NewSessionRepo(redisClient)
	tokens, err := auth.NewTokens(sessionKey, cache, time.Now)
	if err != nil {
		enforcer.Close()
		cleanup()
		return nil, nil, err
	}
	cap := captcha.NewCaptcha(redisClient, captcha.WithKeyPrefix("cdn-license:seller:captcha"))
	sellers := &service.SellerServices{Repo: adminRepo, Auth: biz.NewSellerAuth(adminRepo, cache, tokens, cap, time.Now), Licenses: biz.NewLicenseAdmin(adminRepo, time.Now), Authorizer: enforcer, CaptchaClient: cap, SyncAPIs: syncAPIs, Report: func(err error) { ctx.GetLogger().Error(ctx.Context(), "license seller operation failed", "error", err) }}
	httpServer, err := server.NewRestServer(ctx, service.NewHealthService(), assets.Web, server.ClientOptions{Service: clientService, Source: source, Seller: sellers})
	if err != nil {
		enforcer.Close()
		cleanup()
		return nil, nil, err
	}
	return bootstrap.NewApp(ctx, httpServer), func() { enforcer.Close(); cleanup() }, nil
}
