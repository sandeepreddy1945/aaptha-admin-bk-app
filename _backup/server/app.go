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
	"github.com/aaptha-admin-bk-app/internal/httpapi"
	"github.com/aaptha-admin-bk-app/internal/logging"
	"github.com/aaptha-admin-bk-app/internal/messaging"
	"github.com/aaptha-admin-bk-app/internal/remotecfg"
	"github.com/aaptha-admin-bk-app/internal/service"
	"github.com/aaptha-admin-bk-app/internal/store"
	"github.com/aaptha-admin-bk-app/internal/tasks"
)

type Application struct {
	Router           *gin.Engine
	Users            *service.Users
	Clients          *service.Clients
	ClientFiles      *service.ClientFiles
	Billing          *service.Billing
	Onboarding       *service.Onboarding
	Care             *service.Care
	ContactInquiries *service.ContactInquiries
	WorkflowItems    *service.WorkflowItems
	Identifiers      *service.Identifiers
	Addresses        *service.Addresses
	Locations        *service.Locations
	Postgres         *store.Postgres
	Timescale        *store.Timescale
	Redis            *store.RedisCache
	NATS             *messaging.Broker
	Tasks            *tasks.Runtime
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
	rustFS, err := store.NewRustFS(cfg)
	if err != nil {
		_ = redisCache.Close()
		_ = timescaleStore.Close()
		_ = postgresStore.Close()
		return nil, err
	}
	invoiceStore, err := rustFS.ForBucket(cfg.RustFSInvoiceBucket)
	if err != nil {
		_ = redisCache.Close()
		_ = timescaleStore.Close()
		_ = postgresStore.Close()
		return nil, err
	}
	onboardingStore, err := rustFS.ForBucket(cfg.RustFSOnboardingBucket)
	if err != nil {
		_ = redisCache.Close()
		_ = timescaleStore.Close()
		_ = postgresStore.Close()
		return nil, err
	}
	// Assign interfaces only when Redis is configured; a nil *RedisCache stored in an interface is not nil.
	var userCache service.UserCache
	var profileCache service.CasdoorProfileCache
	if redisCache != nil {
		userCache = redisCache
		profileCache = redisCache
	}
	users := service.NewUsersWithCache(postgresStore, userCache, cfg.UserCacheTTL)
	clients := service.NewClients(postgresStore)
	var clientFileStorage service.ClientFileStorage
	if rustFS != nil {
		clientFileStorage = rustFS
	}
	var invoicePDFStorage service.InvoicePDFStorage
	if invoiceStore != nil {
		invoicePDFStorage = invoiceStore
	}
	var onboardingDocumentStorage service.OnboardingObjectStorage
	if onboardingStore != nil {
		onboardingDocumentStorage = onboardingStore
	}
	clientFiles := service.NewClientFiles(clients, clientFileStorage)
	billing := service.NewBilling(clients, invoicePDFStorage)
	onboarding := service.NewOnboarding(postgresStore, onboardingDocumentStorage, cfg.MaxClientFileBytes)
	care := service.NewCare(postgresStore)
	contactInquiries := service.NewContactInquiries(postgresStore)
	workflowItems := service.NewWorkflowItems(postgresStore)
	identifiers := service.NewIdentifiers(postgresStore)
	addresses := service.NewAddresses(postgresStore)
	locations := service.NewLocations(postgresStore, timescaleStore)
	if err := locations.SyncAllMirror(ctx); err != nil {
		_ = redisCache.Close()
		_ = timescaleStore.Close()
		_ = postgresStore.Close()
		return nil, fmt.Errorf("initial PostgreSQL/TimescaleDB location sync: %w", err)
	}
	casdoorClient := casdoorsdk.NewClient(cfg.CasdoorEndpoint, cfg.CasdoorClientID, cfg.CasdoorClientSecret, cfg.CasdoorCertificate, cfg.CasdoorOrganization, cfg.CasdoorApplication)
	remoteConfigClient, err := store.NewRemoteConfig(ctx, cfg)
	if err != nil {
		_ = redisCache.Close()
		_ = timescaleStore.Close()
		_ = postgresStore.Close()
		return nil, err
	}
	remoteConfig := remotecfg.New(remoteConfigClient, cfg.RemoteConfigEnabled, cfg.RemoteConfigCacheTTL, cfg.RemoteConfigKeys)
	profiles := service.NewProfiles(casdoorClient, profileCache, cfg.UserCacheTTL)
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
	return &Application{
		Router:           httpapi.NewRouter(cfg, casdoorClient, users, profiles, clients, clientFiles, billing, onboarding, care, contactInquiries, workflowItems, identifiers, addresses, locations, remoteConfig, natsBroker),
		Users:            users,
		Clients:          clients,
		ClientFiles:      clientFiles,
		Billing:          billing,
		Onboarding:       onboarding,
		Care:             care,
		ContactInquiries: contactInquiries,
		WorkflowItems:    workflowItems,
		Identifiers:      identifiers,
		Addresses:        addresses,
		Locations:        locations,
		Postgres:         postgresStore,
		Timescale:        timescaleStore,
		Redis:            redisCache,
		NATS:             natsBroker,
		Tasks:            taskRuntime,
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
