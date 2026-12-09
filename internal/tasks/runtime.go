package tasks

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hibiken/asynq"

	"github.com/aaptha-admin-bk-app/internal/logging"
)

// TypeHeartbeat is the asynq task type printed by the scheduled heartbeat job.
const TypeHeartbeat = "aaptha:heartbeat"

// Runtime runs an asynq worker and a cron-based scheduler on the same Redis.
// A nil *Runtime means background tasks are not configured.
type Runtime struct {
	server    *asynq.Server
	scheduler *asynq.Scheduler
}

// NewRuntime builds the worker and scheduler. A blank redisURL returns a nil Runtime and no error.
// schedule uses cron syntax, for example "*/5 * * * *" for every 5 minutes.
func NewRuntime(redisURL, schedule string) (*Runtime, error) {
	if strings.TrimSpace(redisURL) == "" {
		return nil, nil
	}
	redisOpt, err := asynq.ParseRedisURI(redisURL)
	if err != nil {
		return nil, fmt.Errorf("parse Redis URL for background tasks: %w", err)
	}

	server := asynq.NewServer(redisOpt, asynq.Config{
		Concurrency: 5,
		Queues:      map[string]int{"default": 1},
	})
	scheduler := asynq.NewScheduler(redisOpt, &asynq.SchedulerOpts{Location: time.Local})
	if _, err := scheduler.Register(schedule, asynq.NewTask(TypeHeartbeat, nil)); err != nil {
		return nil, fmt.Errorf("register scheduled heartbeat with schedule %q: %w", schedule, err)
	}
	return &Runtime{server: server, scheduler: scheduler}, nil
}

// Start begins processing tasks and firing scheduled enqueues. It returns immediately.
func (r *Runtime) Start() error {
	if r == nil {
		return nil
	}
	mux := asynq.NewServeMux()
	mux.HandleFunc(TypeHeartbeat, handleHeartbeat)
	if err := r.server.Start(mux); err != nil {
		return fmt.Errorf("start asynq worker: %w", err)
	}
	if err := r.scheduler.Start(); err != nil {
		r.server.Shutdown()
		return fmt.Errorf("start asynq scheduler: %w", err)
	}
	logging.Infof("Background task worker and scheduler started")
	return nil
}

// Stop shuts down the scheduler and worker. It is safe to call on a nil Runtime.
func (r *Runtime) Stop() error {
	if r == nil {
		return nil
	}
	r.scheduler.Shutdown()
	r.server.Shutdown()
	return nil
}

func handleHeartbeat(_ context.Context, task *asynq.Task) error {
	line := fmt.Sprintf("Scheduled task %s ran at %s", task.Type(), time.Now().Format(time.RFC3339))
	fmt.Println(line)
	logging.Infof("%s", line)
	return nil
}
