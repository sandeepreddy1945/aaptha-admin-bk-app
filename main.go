package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/aaptha-admin-bk-app/internal/config"
	"github.com/aaptha-admin-bk-app/internal/logging"
	"github.com/aaptha-admin-bk-app/server"
)

func main() {
	if err := logging.Init(""); err != nil {
		log.New(os.Stderr, "", log.LstdFlags).Fatalf("initialize daily file logger: %v", err)
	}
	defer logging.Close()

	if err := run(); err != nil {
		logging.Errorf("API stopped: %v", err)
		_ = logging.Close()
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	app, err := server.New(context.Background(), cfg)
	if err != nil {
		return err
	}
	defer func() {
		if err := app.Close(); err != nil {
			logging.Errorf("close backend resources: %v", err)
		}
	}()

	httpServer := &http.Server{
		Addr:              cfg.Address,
		Handler:           app.Router,
		ReadHeaderTimeout: 10 * time.Second,
	}
	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(shutdown)
	go func() {
		<-shutdown
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(ctx); err != nil {
			logging.Errorf("graceful shutdown failed: %v", err)
		}
	}()

	logging.Infof("Aaptha Admin API listening on %s", cfg.Address)
	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
