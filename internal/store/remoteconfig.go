package store

import (
	"context"
	"fmt"

	firebase "firebase.google.com/go/v4"
	firebaseRemoteConfig "firebase.google.com/go/v4/remoteconfig"
	"google.golang.org/api/option"

	"github.com/aaptha-admin-bk-app/internal/config"
)

// NewRemoteConfig initializes the Firebase Remote Config client when enabled.
// User identity and profiles are handled by Casdoor and PostgreSQL, not Firebase.
func NewRemoteConfig(ctx context.Context, cfg config.Config) (*firebaseRemoteConfig.Client, error) {
	if !cfg.RemoteConfigEnabled {
		return nil, nil
	}
	firebaseConfig := &firebase.Config{}
	if cfg.ProjectID != "" {
		firebaseConfig.ProjectID = cfg.ProjectID
	}
	options := make([]option.ClientOption, 0, 1)
	if cfg.CredentialsFile != "" {
		options = append(options, option.WithCredentialsFile(cfg.CredentialsFile))
	}
	app, err := firebase.NewApp(ctx, firebaseConfig, options...)
	if err != nil {
		return nil, fmt.Errorf("initialize Firebase Admin SDK: %w", err)
	}
	client, err := app.RemoteConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("initialize Firebase Remote Config: %w", err)
	}
	return client, nil
}
