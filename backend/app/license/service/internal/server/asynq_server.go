package server

import (
	"cdn-go/app/license/service/internal/task"
	"context"
	"github.com/hibiken/asynq"
)

type AsynqServer struct {
	worker    *asynq.Server
	scheduler *asynq.Scheduler
	mux       *asynq.ServeMux
}

func NewAsynqServer(opt asynq.RedisConnOpt, tasks *task.Tasks) (*AsynqServer, error) {
	w := asynq.NewServer(opt, asynq.Config{Concurrency: 4, Queues: map[string]int{task.Queue: 1}})
	s := asynq.NewScheduler(opt, &asynq.SchedulerOpts{Location: nil})
	for _, job := range task.PeriodicTasks() {
		if _, err := s.Register("@every 1m", job, task.PeriodicOptions()...); err != nil {
			return nil, err
		}
	}
	mux := asynq.NewServeMux()
	mux.HandleFunc(task.MailType, tasks.Mail)
	mux.HandleFunc(task.DispatchType, tasks.Dispatch)
	mux.HandleFunc(task.OrderTimeoutType, tasks.TimeoutOrders)
	mux.HandleFunc(task.CheckCleanupType, tasks.CleanupChecks)
	mux.HandleFunc(task.IdempotencyCleanupType, tasks.CleanupIdempotency)
	return &AsynqServer{w, s, mux}, nil
}
func (s *AsynqServer) Start(context.Context) error {
	if err := s.worker.Start(s.mux); err != nil {
		return err
	}
	if err := s.scheduler.Start(); err != nil {
		s.worker.Shutdown()
		return err
	}
	return nil
}
func (s *AsynqServer) Stop(context.Context) error {
	s.scheduler.Shutdown()
	s.worker.Shutdown()
	return nil
}
