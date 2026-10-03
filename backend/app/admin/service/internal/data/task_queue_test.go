package data

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"
	conf "github.com/tx7do/kratos-bootstrap/api/gen/go/conf/v1"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	"cdn-go/pkg/task"
)

// M0-02: API 侧生产者不启动 worker，也能保留原任务载荷和投递选项。
func TestTaskQueue_EnqueuesWithoutWorker(t *testing.T) {
	redis := miniredis.RunT(t)
	cfg := &conf.Server_Asynq{RedisClientOpts: &conf.Server_Asynq_RedisOpt{
		RedisOpt: &conf.Server_Asynq_RedisClientOpt{Addr: redis.Addr(), Db: 3},
	}}
	queue, err := newTaskQueue(cfg)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, queue.client.Close()) })
	payload := &task.BroadcastMessageTaskData{MessageId: 42, TenantId: 7}
	require.NoError(t, queue.NewTask(task.BroadcastMessageTaskType, payload,
		asynq.TaskID("fake-broadcast-task"), asynq.Queue("notifications"),
		asynq.MaxRetry(3), asynq.Timeout(30*time.Second)))
	opt, err := TaskRedisConnOpt(cfg)
	require.NoError(t, err)
	inspector := asynq.NewInspector(opt)
	t.Cleanup(func() { require.NoError(t, inspector.Close()) })
	info, err := inspector.GetTaskInfo("notifications", "fake-broadcast-task")
	require.NoError(t, err)
	require.Equal(t, task.BroadcastMessageTaskType, info.Type)
	require.Equal(t, asynq.TaskStatePending, info.State)
	require.Equal(t, 3, info.MaxRetry)
	require.Equal(t, 30*time.Second, info.Timeout)
	var decoded task.BroadcastMessageTaskData
	require.NoError(t, json.Unmarshal(info.Payload, &decoded))
	require.Equal(t, *payload, decoded)
	require.Error(t, queue.NewTask("", payload))
	require.Error(t, queue.NewTask(task.BroadcastMessageTaskType, make(chan int)))
}

// M0-08：生产者与消费者读取相同环境覆盖，不修改共享配置副本。 / Producers and workers consume the same override without mutating bootstrap configuration.
func TestM008TaskQueueEnvironment(t *testing.T) {
	t.Setenv("CDN_MASTER_TASK_REDIS_URI", "redis://127.0.0.1:6399/4")
	ctx := bootstrap.NewContextWithParam(context.Background(), nil, &conf.Bootstrap{Server: &conf.Server{Asynq: &conf.Server_Asynq{RedisClientOpts: &conf.Server_Asynq_Uri{Uri: "redis://127.0.0.1:6379/1"}}}}, nil)
	cfg := TaskQueueConfig(ctx)
	opt, err := TaskRedisConnOpt(cfg)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1:6399", opt.(asynq.RedisClientOpt).Addr)
	require.Equal(t, 4, opt.(asynq.RedisClientOpt).DB)
	require.Equal(t, "redis://127.0.0.1:6379/1", ctx.GetConfig().GetServer().GetAsynq().GetUri())
	t.Setenv("CDN_MASTER_TASK_REDIS_URI", "")
	_, err = TaskRedisConnOpt(TaskQueueConfig(ctx))
	require.Error(t, err)
}

// M0-02: 生产者与 worker 使用同一配置，包括 Redis DB 与超时设置。
func TestTaskRedisConnOpt_SharedConfiguration(t *testing.T) {
	cfg := &conf.Server_Asynq{
		RedisClientOpts: &conf.Server_Asynq_RedisOpt{RedisOpt: &conf.Server_Asynq_RedisClientOpt{
			Addr: "127.0.0.1:6379", Network: "tcp", Db: 3, PoolSize: 5,
		}},
		DialTimeout: durationpb.New(time.Second), ReadTimeout: durationpb.New(2 * time.Second),
		WriteTimeout: durationpb.New(3 * time.Second),
	}
	opt, err := TaskRedisConnOpt(cfg)
	require.NoError(t, err)
	plain, ok := opt.(*asynq.RedisClientOpt)
	require.True(t, ok)
	require.Equal(t, 3, plain.DB)
	require.Equal(t, 5, plain.PoolSize)
	require.Equal(t, time.Second, plain.DialTimeout)
	require.Equal(t, 2*time.Second, plain.ReadTimeout)
	require.Equal(t, 3*time.Second, plain.WriteTimeout)
	opt, err = TaskRedisConnOpt(&conf.Server_Asynq{RedisClientOpts: &conf.Server_Asynq_Uri{Uri: "redis://127.0.0.1:6379/4"}})
	require.NoError(t, err)
	uriOpt, ok := opt.(asynq.RedisClientOpt)
	require.True(t, ok)
	require.Equal(t, 4, uriOpt.DB)
	_, err = TaskRedisConnOpt(&conf.Server_Asynq{RedisClientOpts: &conf.Server_Asynq_Uri{Uri: ":invalid"}})
	require.Error(t, err)
}

func TestTaskQueue_DisabledOrUnsupportedCodec(t *testing.T) {
	queue, err := newTaskQueue(nil)
	require.Error(t, err)
	require.Nil(t, queue)
	queue, err = newTaskQueue(&conf.Server_Asynq{Codec: proto.String("unsupported-test-codec")})
	require.Error(t, err)
	require.Nil(t, queue)
}

// M0-08：所有连接模式都必须显式声明端点，不回落到隐含 localhost。 / Every connection mode requires explicit endpoints rather than implicit localhost.
func TestM008TaskRedisRejectsMissingEndpoints(t *testing.T) {
	for _, cfg := range []*conf.Server_Asynq{
		{},
		{RedisClientOpts: &conf.Server_Asynq_Uri{Uri: "redis://"}},
		{RedisClientOpts: &conf.Server_Asynq_RedisOpt{RedisOpt: &conf.Server_Asynq_RedisClientOpt{}}},
		{RedisClientOpts: &conf.Server_Asynq_RedisClusterOpt{RedisClusterOpt: &conf.Server_Asynq_RedisClusterClientOpt{}}},
		{RedisClientOpts: &conf.Server_Asynq_RedisFailoverOpt{RedisFailoverOpt: &conf.Server_Asynq_RedisFailoverClientOpt{}}},
	} {
		_, err := TaskRedisConnOpt(cfg)
		require.Error(t, err)
	}
}
