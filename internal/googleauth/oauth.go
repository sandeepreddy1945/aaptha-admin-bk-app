package googleauth

import (
	"context"
	"fmt"
	"os"
	"strings"

	"golang.org/x/oauth2/google"
	"google.golang.org/api/option"

	"github.com/aaptha-admin-bk-app/internal/config"
)

// DriveScope grants read and write access to Drive files shared with the service account.
const DriveScope = "https://www.googleapis.com/auth/drive"

// GmailSendScope allows sending mail only.
const GmailSendScope = "https://www.googleapis.com/auth/gmail.send"

// ClientOption returns credentials for a Google service account key file with the given scopes.
// It returns nil and no error when no key file is configured. Shared by every Google service.
func ClientOption(cfg config.Config, scopes ...string) (option.ClientOption, error) {
	keyFile := strings.TrimSpace(cfg.GoogleServiceAccountKeyFile)
	if keyFile == "" {
		return nil, nil
	}
	if _, err := os.Stat(keyFile); err != nil {
		return nil, fmt.Errorf("read Google service account key file: %w", err)
	}
	return option.WithAuthCredentialsFile(option.ServiceAccount, keyFile), nil
}

// DelegatedClientOption returns credentials that act as subject through domain-wide delegation.
// It returns nil and no error when no key file is configured.
func DelegatedClientOption(ctx context.Context, cfg config.Config, subject string, scopes ...string) (option.ClientOption, error) {
	keyFile := strings.TrimSpace(cfg.GoogleServiceAccountKeyFile)
	if keyFile == "" {
		return nil, nil
	}
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return nil, fmt.Errorf("the mailbox to act as is required for domain-wide delegation")
	}
	keyData, err := os.ReadFile(keyFile)
	if err != nil {
		return nil, fmt.Errorf("read Google service account key file: %w", err)
	}
	jwtConfig, err := google.JWTConfigFromJSON(keyData, scopes...)
	if err != nil {
		return nil, fmt.Errorf("parse Google service account key file: %w", err)
	}
	jwtConfig.Subject = subject
	return option.WithTokenSource(jwtConfig.TokenSource(ctx)), nil
}
