package main

import (
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data"
	"cdn-go/app/license/service/internal/server"
	"cdn-go/app/license/service/internal/task"
	"cdn-go/pkg/mailer"
	"context"
	"errors"
	"fmt"
	"github.com/go-kratos/kratos/v2"
	"github.com/hibiken/asynq"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"net/url"
	"os"
	"time"
)

func licenseTaskRedis(cfg *conf.Bootstrap) (asynq.RedisConnOpt, error) {
	uri := cfg.GetServer().GetAsynq().GetUri()
	if value, ok := os.LookupEnv("CDN_LICENSE_TASK_REDIS_URI"); ok {
		uri = value
	}
	u, err := url.Parse(uri)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("license task Redis URI is required")
	}
	opt, err := asynq.ParseRedisURI(uri)
	var badURL *url.Error
	if errors.As(err, &badURL) {
		return nil, fmt.Errorf("invalid license task Redis URI: %w", badURL.Err)
	}
	return opt, err
}
func licenseProducer(cfg *conf.Bootstrap) (*asynq.Client, task.Enqueue, error) {
	opt, err := licenseTaskRedis(cfg)
	if err != nil {
		return nil, nil, err
	}
	client := asynq.NewClient(opt)
	enqueue := func(ctx context.Context, t *asynq.Task, opts ...asynq.Option) error {
		_, err := client.EnqueueContext(ctx, t, opts...)
		return err
	}
	return client, enqueue, nil
}
func initLicenseTask(ctx *bootstrap.Context, cfg *conf.Bootstrap, repositories *data.Data) (*kratos.App, func(), error) {
	c, err := task.LoadConfig()
	if err != nil {
		return nil, nil, err
	}
	producer, enqueue, err := licenseProducer(cfg)
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() {
		if err := producer.Close(); err != nil {
			ctx.GetLogger().Error(ctx.Context(), "close license producer", "error", err)
		}
	}
	tasks := &task.Tasks{Repo: data.NewStoreRepo(repositories), Enqueue: enqueue, Now: time.Now, Config: c, Send: func(ctx context.Context, j *biz.MailJob) error {
		if j.Config == nil {
			return fmt.Errorf("missing mail configuration")
		}
		return mailer.SendMail(ctx, *j.Config, []string{j.To}, j.Subject, j.Body)
	}}
	opt, err := licenseTaskRedis(cfg)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	worker, err := server.NewAsynqServer(opt, tasks)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return bootstrap.NewApp(ctx, worker), cleanup, nil
}
