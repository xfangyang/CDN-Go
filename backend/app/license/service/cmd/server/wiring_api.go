package main

import (
	"context"
	"crypto/ed25519"
	"os"
	"strings"
	"time"

	"cdn-go/app/license/service/cmd/server/assets"
	"cdn-go/app/license/service/internal/auth"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data"
	"cdn-go/app/license/service/internal/server"
	"cdn-go/app/license/service/internal/service"
	"cdn-go/app/license/service/internal/task"
	"cdn-go/pkg/authorizer"
	"cdn-go/pkg/licenseproto"
	"errors"
	"github.com/go-kratos/kratos/v2"
	"github.com/hibiken/asynq"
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
	releases, closeReleases, err := releaseServices(repositories, key.Public().(ed25519.PublicKey), func(err error) {
		ctx.GetLogger().Error(ctx.Context(), "license release operation failed", "error", err)
	})
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	baseCleanup := cleanup
	cleanup = func() {
		if err := closeReleases(); err != nil {
			ctx.GetLogger().Error(ctx.Context(), "close release storage", "error", err)
		}
		baseCleanup()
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
	if err = adminRepo.InitializeStore(ctx.Context(), registry); err != nil {
		cleanup()
		return nil, nil, err
	}
	if err = adminRepo.InitializeReleases(ctx.Context(), registry); err != nil {
		cleanup()
		return nil, nil, err
	}
	settings, err := task.LoadConfig()
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	producer, enqueue, err := licenseProducer(cfg)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	previousCleanup := cleanup
	cleanup = func() {
		if err := producer.Close(); err != nil {
			ctx.GetLogger().Error(ctx.Context(), "close license producer", "error", err)
		}
		previousCleanup()
	}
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
	storeRepo := data.NewStoreRepo(repositories)
	storeKey, err := storeRepo.StoreSessionKey(ctx.Context())
	if err != nil {
		enforcer.Close()
		cleanup()
		return nil, nil, err
	}
	defer clear(storeKey)
	storeTokens, err := auth.NewStoreTokens(storeKey, cache, time.Now)
	if err != nil {
		enforcer.Close()
		cleanup()
		return nil, nil, err
	}
	orders, err := biz.NewOrders(storeRepo, time.Now, settings.OrderTimeout)
	if err != nil {
		enforcer.Close()
		cleanup()
		return nil, nil, err
	}
	selfService, err := biz.NewSelfService(storeRepo, time.Now)
	if err != nil {
		enforcer.Close()
		cleanup()
		return nil, nil, err
	}
	store := &service.StoreServices{Repo: storeRepo, Auth: biz.NewStoreAuth(storeRepo, cache, storeTokens, time.Now), Orders: orders, SelfService: selfService, Now: time.Now, CodeTTL: settings.CodeTTL, Authorizer: enforcer, Report: func(err error) { ctx.GetLogger().Error(ctx.Context(), "license store operation failed", "error", err) }, WakeMail: func(c context.Context) error {
		err := enqueue(c, asynq.NewTask(task.DispatchType, nil), task.PeriodicOptions()...)
		if errors.Is(err, asynq.ErrDuplicateTask) {
			return nil
		}
		return err
	}}
	httpServer, err := server.NewRestServer(ctx, service.NewHealthService(), assets.Web, server.ClientOptions{Service: clientService, Source: source, Seller: sellers, Store: store, Releases: releases})
	if err != nil {
		enforcer.Close()
		cleanup()
		return nil, nil, err
	}
	return bootstrap.NewApp(ctx, httpServer), func() { enforcer.Close(); cleanup() }, nil
}
