package data

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net/url"

	"github.com/go-kratos/kratos/v2/encoding"
	_ "github.com/go-kratos/kratos/v2/encoding/json"
	"github.com/hibiken/asynq"
	tlsUtils "github.com/tx7do/go-utils/tls"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"github.com/tx7do/kratos-transport/broker"
)

// TaskQueue 仅投递任务，不创建 worker 或 scheduler / Producer-only queue client.
type TaskQueue struct {
	client *asynq.Client
	codec  encoding.Codec
}

func NewTaskQueue(ctx *bootstrap.Context) (*TaskQueue, func(), error) {
	cfg := ctx.GetConfig().GetServer().GetAsynq()
	queue, err := newTaskQueue(cfg)
	if err != nil {
		return nil, nil, err
	}
	return queue, func() {
		if queue != nil {
			if err := queue.client.Close(); err != nil {
				ctx.GetLogger().Error(ctx.Context(), "close task queue failed", "error", err)
			}
		}
	}, nil
}

func newTaskQueue(cfg *conf.Server_Asynq) (*TaskQueue, error) {
	if cfg == nil {
		return nil, nil
	}
	codecName := cfg.GetCodec()
	if codecName == "" {
		codecName = "json"
	}
	codec := encoding.GetCodec(codecName)
	if codec == nil {
		return nil, fmt.Errorf("unsupported task codec %q", codecName)
	}
	opt, err := TaskRedisConnOpt(cfg)
	if err != nil {
		return nil, err
	}
	return &TaskQueue{client: asynq.NewClient(opt), codec: codec}, nil
}

func (q *TaskQueue) NewTask(typeName string, msg any, opts ...asynq.Option) error {
	if typeName == "" {
		return fmt.Errorf("task type cannot be empty")
	}
	payload, err := broker.Marshal(q.codec, msg)
	if err != nil {
		return err
	}
	_, err = q.client.Enqueue(asynq.NewTask(typeName, payload, opts...), opts...)
	return err
}

// TaskRedisConnOpt 让 producer 与 worker 复用同一份连接配置。
func TaskRedisConnOpt(cfg *conf.Server_Asynq) (asynq.RedisConnOpt, error) {
	var tlsConfig *tls.Config
	var err error
	if cfg.GetTls() != nil {
		tlsCfg := cfg.GetTls()
		if tlsCfg.File != nil {
			tlsConfig, err = tlsUtils.LoadClientTlsConfigFile(tlsCfg.File.GetKeyPath(), tlsCfg.File.GetCertPath(), tlsCfg.File.GetCaPath())
		} else if tlsCfg.Config != nil {
			tlsConfig, err = tlsUtils.LoadClientTlsConfigString(tlsCfg.Config.GetKeyPem(), tlsCfg.Config.GetCertPem(), tlsCfg.Config.GetCaPem())
		}
		if err != nil {
			return nil, fmt.Errorf("task Redis TLS configuration: %w", err)
		}
	}
	dial, read, write := cfg.GetDialTimeout().AsDuration(), cfg.GetReadTimeout().AsDuration(), cfg.GetWriteTimeout().AsDuration()
	switch cfg.GetRedisClientOpts().(type) {
	case *conf.Server_Asynq_RedisOpt:
		v := cfg.GetRedisOpt()
		return &asynq.RedisClientOpt{Network: v.GetNetwork(), Addr: v.GetAddr(), Username: v.GetUsername(), Password: v.GetPassword(), DB: int(v.GetDb()), PoolSize: int(v.GetPoolSize()), DialTimeout: dial, ReadTimeout: read, WriteTimeout: write, TLSConfig: tlsConfig}, nil
	case *conf.Server_Asynq_RedisClusterOpt:
		v := cfg.GetRedisClusterOpt()
		return &asynq.RedisClusterClientOpt{Addrs: v.GetAddrs(), MaxRedirects: int(v.GetMaxRedirects()), Username: v.GetUsername(), Password: v.GetPassword(), DialTimeout: dial, ReadTimeout: read, WriteTimeout: write, TLSConfig: tlsConfig}, nil
	case *conf.Server_Asynq_RedisFailoverOpt:
		v := cfg.GetRedisFailoverOpt()
		return &asynq.RedisFailoverClientOpt{MasterName: v.GetMasterName(), SentinelAddrs: v.GetSentinelAddrs(), SentinelUsername: v.GetSentinelUsername(), SentinelPassword: v.GetSentinelPassword(), Username: v.GetUsername(), Password: v.GetPassword(), PoolSize: int(v.GetPoolSize()), DialTimeout: dial, ReadTimeout: read, WriteTimeout: write, TLSConfig: tlsConfig}, nil
	case *conf.Server_Asynq_Uri:
		if cfg.GetUri() != "" {
			opt, err := asynq.ParseRedisURI(cfg.GetUri())
			var urlErr *url.Error
			if errors.As(err, &urlErr) {
				return nil, fmt.Errorf("parse task Redis URI: %w", urlErr.Err)
			}
			return opt, err
		}
	}
	return &asynq.RedisClientOpt{Addr: "127.0.0.1:6379", DialTimeout: dial, ReadTimeout: read, WriteTimeout: write, TLSConfig: tlsConfig}, nil
}
