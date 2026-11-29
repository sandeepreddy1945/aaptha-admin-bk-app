package server

import (
	"context"
	"errors"
	"fmt"

	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/config"
	"github.com/aaptha-admin-bk-app/internal/httpapi"
	"github.com/aaptha-admin-bk-app/internal/remotecfg"
	"github.com/aaptha-admin-bk-app/internal/service"
	"github.com/aaptha-admin-bk-app/internal/store"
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
	Store            *store.Firestore
	Postgres         *store.Postgres
	Timescale        *store.Timescale
	Redis            *store.RedisCache
}

func New(ctx context.Context, cfg config.Config) (*Application, error) {
	firebaseStore, err := store.NewFirestore(ctx, cfg)
	if err != nil {
		return nil, err
	}
	postgresStore, err := store.NewPostgres(ctx, cfg)
	if err != nil {
		_ = firebaseStore.Close()
		return nil, err
	}
	timescaleStore, err := store.NewTimescale(ctx, cfg)
	if err != nil {
		_ = postgresStore.Close()
		_ = firebaseStore.Close()
		return nil, err
	}
	redisCache, err := store.NewRedisCache(cfg.RedisURL)
	if err != nil {
		_ = timescaleStore.Close()
		_ = postgresStore.Close()
		_ = firebaseStore.Close()
		return nil, err
	}
	rustFS, err := store.NewRustFS(cfg)
	if err != nil {
		_ = redisCache.Close()
		_ = timescaleStore.Close()
		_ = postgresStore.Close()
		_ = firebaseStore.Close()
		return nil, err
	}
	invoiceStore, err := rustFS.ForBucket(cfg.RustFSInvoiceBucket)
	if err != nil {
		_ = redisCache.Close()
		_ = timescaleStore.Close()
		_ = postgresStore.Close()
		_ = firebaseStore.Close()
		return nil, err
	}
	onboardingStore, err := rustFS.ForBucket(cfg.RustFSOnboardingBucket)
	if err != nil {
		_ = redisCache.Close()
		_ = timescaleStore.Close()
		_ = postgresStore.Close()
		_ = firebaseStore.Close()
		return nil, err
	}
	users := service.NewUsersWithMirrorAndCache(postgresStore, firebaseStore, redisCache, cfg.UserCacheTTL)
	if err := users.MigrateLegacyProfiles(ctx); err != nil {
		_ = redisCache.Close()
		_ = timescaleStore.Close()
		_ = postgresStore.Close()
		_ = firebaseStore.Close()
		return nil, fmt.Errorf("initial Firestore-to-PostgreSQL profile migration: %w", err)
	}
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
		_ = firebaseStore.Close()
		return nil, fmt.Errorf("initial PostgreSQL/TimescaleDB location sync: %w", err)
	}
	remoteConfig := remotecfg.New(firebaseStore.RemoteConfig, cfg.RemoteConfigEnabled, cfg.RemoteConfigCacheTTL, cfg.RemoteConfigKeys)
	return &Application{
		Router:           httpapi.NewRouter(cfg, firebaseStore, users, clients, clientFiles, billing, onboarding, care, contactInquiries, workflowItems, identifiers, addresses, locations, remoteConfig),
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
		Store:            firebaseStore,
		Postgres:         postgresStore,
		Timescale:        timescaleStore,
		Redis:            redisCache,
	}, nil
}

func (a *Application) Close() error {
	return errors.Join(a.Redis.Close(), a.Timescale.Close(), a.Postgres.Close(), a.Store.Close())
}
