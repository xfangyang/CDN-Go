package data

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net/url"
	"os"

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
	cfg := TaskQueueConfig(ctx)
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

// TaskQueueConfig 共用独立队列配置；缓存 Redis 覆盖不改变任务队列。 / Share explicit queue configuration, separate from cache Redis overrides.
func TaskQueueConfig(ctx *bootstrap.Context) *conf.Server_Asynq {
	cfg := ctx.GetConfig().GetServer().GetAsynq()
	if cfg != nil {
		if uri, ok := os.LookupEnv("CDN_MASTER_TASK_REDIS_URI"); ok {
			cfg.RedisClientOpts = &conf.Server_Asynq_Uri{Uri: uri}
		}
	}
	return cfg
}

func newTaskQueue(cfg *conf.Server_Asynq) (*TaskQueue, error) {
	if cfg == nil {
		return nil, fmt.Errorf("asynq configuration is required for api and task processes")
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
		if v.GetAddr() == "" {
			return nil, fmt.Errorf("task Redis address is required")
		}
		return &asynq.RedisClientOpt{Network: v.GetNetwork(), Addr: v.GetAddr(), Username: v.GetUsername(), Password: v.GetPassword(), DB: int(v.GetDb()), PoolSize: int(v.GetPoolSize()), DialTimeout: dial, ReadTimeout: read, WriteTimeout: write, TLSConfig: tlsConfig}, nil
	case *conf.Server_Asynq_RedisClusterOpt:
		v := cfg.GetRedisClusterOpt()
		if !validTaskRedisAddresses(v.GetAddrs()) {
			return nil, fmt.Errorf("task Redis cluster addresses are required")
		}
		return &asynq.RedisClusterClientOpt{Addrs: v.GetAddrs(), MaxRedirects: int(v.GetMaxRedirects()), Username: v.GetUsername(), Password: v.GetPassword(), DialTimeout: dial, ReadTimeout: read, WriteTimeout: write, TLSConfig: tlsConfig}, nil
	case *conf.Server_Asynq_RedisFailoverOpt:
		v := cfg.GetRedisFailoverOpt()
		if v.GetMasterName() == "" || !validTaskRedisAddresses(v.GetSentinelAddrs()) {
			return nil, fmt.Errorf("task Redis sentinel master and addresses are required")
		}
		return &asynq.RedisFailoverClientOpt{MasterName: v.GetMasterName(), SentinelAddrs: v.GetSentinelAddrs(), SentinelUsername: v.GetSentinelUsername(), SentinelPassword: v.GetSentinelPassword(), Username: v.GetUsername(), Password: v.GetPassword(), PoolSize: int(v.GetPoolSize()), DialTimeout: dial, ReadTimeout: read, WriteTimeout: write, TLSConfig: tlsConfig}, nil
	case *conf.Server_Asynq_Uri:
		if cfg.GetUri() != "" {
			parsed, err := url.Parse(cfg.GetUri())
			if err != nil || parsed.Host == "" {
				return nil, fmt.Errorf("task Redis URI must contain an explicit endpoint")
			}
			opt, err := asynq.ParseRedisURI(cfg.GetUri())
			var urlErr *url.Error
			if errors.As(err, &urlErr) {
				return nil, fmt.Errorf("parse task Redis URI: %w", urlErr.Err)
			}
			return opt, err
		}
	}
	return nil, fmt.Errorf("task Redis endpoint is required")
}

func validTaskRedisAddresses(addresses []string) bool {
	if len(addresses) == 0 {
		return false
	}
	for _, address := range addresses {
		if address == "" {
			return false
		}
	}
	return true
}
