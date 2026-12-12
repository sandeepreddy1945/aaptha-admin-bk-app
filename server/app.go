package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	casdoorsdk "github.com/casdoor/casdoor-go-sdk/casdoorsdk"
	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/config"
	"github.com/aaptha-admin-bk-app/internal/googledrive"
	"github.com/aaptha-admin-bk-app/internal/googlegmail"
	"github.com/aaptha-admin-bk-app/internal/httpapi"
	"github.com/aaptha-admin-bk-app/internal/logging"
	"github.com/aaptha-admin-bk-app/internal/messaging"
	"github.com/aaptha-admin-bk-app/internal/service"
	"github.com/aaptha-admin-bk-app/internal/store"
	"github.com/aaptha-admin-bk-app/internal/tasks"
)

type Application struct {
	Router    *gin.Engine
	Postgres  *store.Postgres
	Timescale *store.Timescale
	Redis     *store.RedisCache
	NATS      *messaging.Broker
	Tasks     *tasks.Runtime
}

func New(ctx context.Context, cfg config.Config) (*Application, error) {
	postgresStore, err := store.NewPostgres(ctx, cfg)
	if err != nil {
		return nil, err
	}
	timescaleStore, err := store.NewTimescale(ctx, cfg)
	if err != nil {
		_ = postgresStore.Close()
		return nil, err
	}
	redisCache, err := store.NewRedisCache(cfg.RedisURL)
	if err != nil {
		_ = timescaleStore.Close()
		_ = postgresStore.Close()
		return nil, err
	}
	casdoorClient := casdoorsdk.NewClient(cfg.CasdoorEndpoint, cfg.CasdoorClientID, cfg.CasdoorClientSecret, cfg.CasdoorCertificate, cfg.CasdoorOrganization, cfg.CasdoorApplication)
	natsBroker, err := messaging.Connect(cfg.NATSURL)
	if err != nil {
		_ = redisCache.Close()
		_ = timescaleStore.Close()
		_ = postgresStore.Close()
		return nil, err
	}
	if err := natsBroker.Subscribe(messaging.MessagesSubject, printNATSMessage); err != nil {
		_ = natsBroker.Close()
		_ = redisCache.Close()
		_ = timescaleStore.Close()
		_ = postgresStore.Close()
		return nil, err
	}
	taskRuntime, err := tasks.NewRuntime(cfg.RedisURL, cfg.TaskSchedule)
	if err != nil {
		_ = natsBroker.Close()
		_ = redisCache.Close()
		_ = timescaleStore.Close()
		_ = postgresStore.Close()
		return nil, err
	}
	if err := taskRuntime.Start(); err != nil {
		_ = taskRuntime.Stop()
		_ = natsBroker.Close()
		_ = redisCache.Close()
		_ = timescaleStore.Close()
		_ = postgresStore.Close()
		return nil, err
	}
	rustfsStore, err := store.NewRustFS(cfg)
	if err != nil {
		_ = taskRuntime.Stop()
		_ = natsBroker.Close()
		_ = redisCache.Close()
		_ = timescaleStore.Close()
		_ = postgresStore.Close()
		return nil, err
	}
	googleDrive, err := googledrive.New(ctx, cfg)
	if err != nil {
		_ = taskRuntime.Stop()
		_ = natsBroker.Close()
		_ = redisCache.Close()
		_ = timescaleStore.Close()
		_ = postgresStore.Close()
		return nil, err
	}
	gmailClient, err := googlegmail.New(ctx, cfg)
	if err != nil {
		_ = taskRuntime.Stop()
		_ = natsBroker.Close()
		_ = redisCache.Close()
		_ = timescaleStore.Close()
		_ = postgresStore.Close()
		return nil, err
	}
	onboardingInvites, err := service.NewOnboardingInvites(gmailClient, cfg.OnboardingFormURL)
	if err != nil {
		_ = taskRuntime.Stop()
		_ = natsBroker.Close()
		_ = redisCache.Close()
		_ = timescaleStore.Close()
		_ = postgresStore.Close()
		return nil, err
	}
	return &Application{
		Router:    httpapi.NewRouter(cfg, casdoorClient, postgresStore, redisCache, service.NewLocations(postgresStore, timescaleStore), service.NewLocationQueue(natsBroker), rustfsStore, googleDrive, gmailClient, onboardingInvites),
		Postgres:  postgresStore,
		Timescale: timescaleStore,
		Redis:     redisCache,
		NATS:      natsBroker,
		Tasks:     taskRuntime,
	}, nil
}

func (a *Application) Close() error {
	return errors.Join(a.Tasks.Stop(), a.NATS.Close(), a.Redis.Close(), a.Timescale.Close(), a.Postgres.Close())
}

// printNATSMessage prints each message received on the sample NATS subject.
func printNATSMessage(data []byte) {
	var message messaging.Message
	if err := json.Unmarshal(data, &message); err != nil {
		logging.Errorf("decode NATS message: %v", err)
		return
	}
	line := fmt.Sprintf("NATS message received at %s: %s", message.SentAt.Format(time.RFC3339), message.Message)
	fmt.Println(line)
	logging.Infof("%s", line)
}
