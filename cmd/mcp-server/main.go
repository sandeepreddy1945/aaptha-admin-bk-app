package main

import (
	"context"
	"fmt"
	"log"
	"os"

	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/aaptha-admin-bk-app/internal/config"
	"github.com/aaptha-admin-bk-app/internal/mcptools"
	"github.com/aaptha-admin-bk-app/internal/service"
	"github.com/aaptha-admin-bk-app/internal/store"
)

func main() {
	if err := run(); err != nil {
		log.Printf("MCP server stopped: %v", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}
	ctx := context.Background()
	storeConfig := cfg
	storeConfig.RemoteConfigEnabled = false
	firebaseStore, err := store.NewFirestore(ctx, storeConfig)
	if err != nil {
		return fmt.Errorf("initialize Firebase/Firestore: %w", err)
	}
	defer func() {
		if err := firebaseStore.Close(); err != nil {
			log.Printf("close Firestore client: %v", err)
		}
	}()
	postgresStore, err := store.NewPostgres(ctx, cfg)
	if err != nil {
		return fmt.Errorf("initialize PostgreSQL: %w", err)
	}
	defer func() {
		if err := postgresStore.Close(); err != nil {
			log.Printf("close PostgreSQL client: %v", err)
		}
	}()
	redisCache, err := store.NewRedisCache(cfg.RedisURL)
	if err != nil {
		return fmt.Errorf("initialize Redis user cache: %w", err)
	}
	defer func() {
		if err := redisCache.Close(); err != nil {
			log.Printf("close Redis client: %v", err)
		}
	}()

	users := service.NewUsersWithMirrorAndCache(postgresStore, firebaseStore, redisCache, cfg.UserCacheTTL)
	if err := users.MigrateLegacyProfiles(ctx); err != nil {
		return fmt.Errorf("initial Firestore-to-PostgreSQL profile migration: %w", err)
	}
	mcp := mcpserver.NewMCPServer("aaptha-admin-users", "1.0.0")
	if err := mcptools.RegisterUserTools(ctx, mcp, users, cfg); err != nil {
		return fmt.Errorf("register user tools: %w", err)
	}

	log.Printf("Aaptha Admin MCP server listening over stdio (mutations enabled: %t)", cfg.MCPAllowMutations)
	if err := mcpserver.ServeStdio(mcp); err != nil {
		return fmt.Errorf("serve MCP over stdio: %w", err)
	}
	return nil
}
