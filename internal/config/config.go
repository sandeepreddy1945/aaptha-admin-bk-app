package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/subosito/gotenv"
)

type Config struct {
	Environment                 string
	Address                     string
	ProjectID                   string
	CredentialsFile             string
	AuthEnabled                 bool
	CasdoorEndpoint             string
	CasdoorClientID             string
	CasdoorClientSecret         string
	CasdoorCertificate          string
	CasdoorOrganization         string
	CasdoorApplication          string
	AllowedOrigins              []string
	MaxCSVBytes                 int64
	MaxCSVRows                  int
	RemoteConfigEnabled         bool
	RemoteConfigCacheTTL        time.Duration
	RemoteConfigKeys            []string
	DatabaseURL                 string
	TimescaleURL                string
	RedisURL                    string
	NATSURL                     string
	TaskSchedule                string
	UserCacheTTL                time.Duration
	RustFSEndpoint              string
	RustFSAccessKey             string
	RustFSSecretKey             string
	RustFSSecretKeyFile         string
	RustFSBucket                string
	RustFSInvoiceBucket         string
	RustFSOnboardingBucket      string
	RustFSRegion                string
	GoogleServiceAccountKeyFile string
	GoogleDriveBaseFolder       string
	GoogleGmailSender           string
	GoogleGmailEnabled          bool
	OnboardingFormURL           string
	MaxClientFileBytes          int64
	MCPAllowMutations           bool
	MCPOperatorUID              string
}

func loadEnvironmentProfile() (string, error) {
	profile := strings.ToLower(envString("AAPTHA_ENV", "local"))
	if profile != "local" && profile != "prod" {
		return "", fmt.Errorf("AAPTHA_ENV must be local or prod, got %q", profile)
	}

	envFile := ".env." + profile
	if _, err := os.Stat(envFile); err == nil {
		if err := gotenv.Load(envFile); err != nil {
			return "", fmt.Errorf("load %s: %w", envFile, err)
		}
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("check %s: %w", envFile, err)
	}

	return profile, nil
}

func Load() (Config, error) {
	profile, err := loadEnvironmentProfile()
	if err != nil {
		return Config{}, err
	}
	projectID := envString("AAPTHA_PROJECT_ID", "")
	if projectID == "" {
		return Config{}, fmt.Errorf("AAPTHA_PROJECT_ID is required for the %s profile", profile)
	}

	cfg := Config{
		Environment:                 profile,
		Address:                     envString("AAPTHA_ADDRESS", ":7070"),
		ProjectID:                   projectID,
		CredentialsFile:             envString("AAPTHA_CREDENTIALS_FILE", ""),
		CasdoorEndpoint:             envString("AAPTHA_CASDOOR_ENDPOINT", ""),
		CasdoorClientID:             envString("AAPTHA_CASDOOR_CLIENT_ID", ""),
		CasdoorClientSecret:         envString("AAPTHA_CASDOOR_CLIENT_SECRET", ""),
		CasdoorOrganization:         envString("AAPTHA_CASDOOR_ORGANIZATION", "built-in"),
		CasdoorApplication:          envString("AAPTHA_CASDOOR_APPLICATION", "app-built-in"),
		AllowedOrigins:              envStringSlice("AAPTHA_ALLOWED_ORIGINS", []string{}),
		RemoteConfigKeys:            envStringSlice("AAPTHA_REMOTE_CONFIG_KEYS", []string{"organization_name", "organization_description", "chatbot_title", "chatbot_page_description", "chatbot_welcome_description", "chatbot_initial_questions", "dashboard_description", "profile_description", "profile_cache_ttl_hours", "notifications_description", "notifications_page_description", "maps_description"}),
		MaxCSVBytes:                 10 << 20,
		MaxCSVRows:                  5000,
		RemoteConfigCacheTTL:        15 * time.Minute,
		DatabaseURL:                 envString("AAPTHA_DATABASE_URL", ""),
		TimescaleURL:                envString("AAPTHA_TIMESCALE_DATABASE_URL", ""),
		RedisURL:                    envString("AAPTHA_REDIS_URL", ""),
		NATSURL:                     envString("AAPTHA_NATS_URL", ""),
		TaskSchedule:                envString("AAPTHA_TASK_SCHEDULE", "*/5 * * * *"),
		UserCacheTTL:                5 * time.Minute,
		RustFSEndpoint:              envString("AAPTHA_RUSTFS_ENDPOINT", ""),
		RustFSAccessKey:             envString("AAPTHA_RUSTFS_ACCESS_KEY", ""),
		RustFSSecretKey:             envString("AAPTHA_RUSTFS_SECRET_KEY", ""),
		RustFSSecretKeyFile:         envString("AAPTHA_RUSTFS_SECRET_KEY_FILE", ""),
		RustFSBucket:                envString("AAPTHA_RUSTFS_BUCKET", "aaptha-client-files"),
		RustFSInvoiceBucket:         envString("AAPTHA_RUSTFS_INVOICE_BUCKET", "invoices"),
		RustFSOnboardingBucket:      envString("AAPTHA_RUSTFS_ONBOARDING_BUCKET", "aaptha-onboarding-documents"),
		RustFSRegion:                envString("AAPTHA_RUSTFS_REGION", "us-east-1"),
		GoogleServiceAccountKeyFile: envString("AAPTHA_GOOGLE_SERVICE_ACCOUNT_KEY_FILE", ""),
		GoogleDriveBaseFolder:       envString("AAPTHA_GOOGLE_DRIVE_BASE_FOLDER", ""),
		GoogleGmailSender:           envString("AAPTHA_GOOGLE_GMAIL_SENDER", ""),
		OnboardingFormURL:           envString("AAPTHA_ONBOARDING_FORM_URL", ""),
		MaxClientFileBytes:          20 << 20,
		MCPAllowMutations:           false,
		MCPOperatorUID:              envString("AAPTHA_MCP_OPERATOR_UID", ""),
	}

	if cfg.AuthEnabled, err = envBool("AAPTHA_AUTH_ENABLED", true); err != nil {
		return Config{}, err
	}
	if cfg.AuthEnabled {
		if cfg.CasdoorEndpoint == "" {
			return Config{}, fmt.Errorf("AAPTHA_CASDOOR_ENDPOINT is required when AAPTHA_AUTH_ENABLED=true")
		}
		certificatePath := envString("AAPTHA_CASDOOR_CERTIFICATE_FILE", "")
		if certificatePath == "" {
			return Config{}, fmt.Errorf("AAPTHA_CASDOOR_CERTIFICATE_FILE is required when AAPTHA_AUTH_ENABLED=true")
		}
		certificate, err := os.ReadFile(certificatePath)
		if err != nil {
			return Config{}, fmt.Errorf("read AAPTHA_CASDOOR_CERTIFICATE_FILE: %w", err)
		}
		cfg.CasdoorCertificate = string(certificate)
	}
	if cfg.MaxCSVBytes, err = envInt64("AAPTHA_MAX_CSV_BYTES", cfg.MaxCSVBytes); err != nil {
		return Config{}, err
	}
	if cfg.MaxCSVRows, err = envInt("AAPTHA_MAX_CSV_ROWS", cfg.MaxCSVRows); err != nil {
		return Config{}, err
	}
	if cfg.RemoteConfigEnabled, err = envBool("AAPTHA_REMOTE_CONFIG_ENABLED", profile == "prod"); err != nil {
		return Config{}, err
	}
	if profile == "local" {
		cfg.RemoteConfigEnabled = false
	}
	if cfg.RemoteConfigCacheTTL, err = envDuration("AAPTHA_REMOTE_CONFIG_CACHE_TTL", cfg.RemoteConfigCacheTTL); err != nil {
		return Config{}, err
	}
	if cfg.UserCacheTTL, err = envDuration("AAPTHA_USER_CACHE_TTL", cfg.UserCacheTTL); err != nil {
		return Config{}, err
	}
	if cfg.MaxClientFileBytes, err = envInt64("AAPTHA_MAX_CLIENT_FILE_BYTES", cfg.MaxClientFileBytes); err != nil {
		return Config{}, err
	}
	if cfg.MaxClientFileBytes <= 0 {
		return Config{}, fmt.Errorf("AAPTHA_MAX_CLIENT_FILE_BYTES must be greater than zero")
	}
	if cfg.GoogleGmailEnabled, err = envBool("AAPTHA_GOOGLE_GMAIL_ENABLED", false); err != nil {
		return Config{}, err
	}
	if cfg.MCPAllowMutations, err = envBool("AAPTHA_MCP_ALLOW_MUTATIONS", false); err != nil {
		return Config{}, err
	}
	if profile == "local" {
		if cfg.DatabaseURL == "" {
			cfg.DatabaseURL = localDatabaseURL(
				"AAPTHA_POSTGRES_DB", "AAPTHA_POSTGRES_USER", "AAPTHA_POSTGRES_PASSWORD",
				"AAPTHA_POSTGRES_HOST", "AAPTHA_POSTGRES_PORT", "aaptha_admin", "aaptha_admin", "localhost", "5433",
			)
		}
		if cfg.TimescaleURL == "" {
			cfg.TimescaleURL = localDatabaseURL(
				"POSTGRES_DB", "POSTGRES_USER", "POSTGRES_PASSWORD",
				"POSTGRES_HOST", "POSTGRES_PORT", "aaptha_admin", "aaptha_admin", "localhost", "5432",
			)
		}
	}
	return cfg, nil
}

func localDatabaseURL(databaseKey, userKey, passwordKey, hostKey, portKey, defaultDatabase, defaultUser, defaultHost, defaultPort string) string {
	password := envString(passwordKey, "")
	if password == "" {
		return ""
	}
	connectionURL := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(envString(userKey, defaultUser), password),
		Host:   net.JoinHostPort(envString(hostKey, defaultHost), envString(portKey, defaultPort)),
		Path:   "/" + envString(databaseKey, defaultDatabase),
	}
	query := connectionURL.Query()
	query.Set("sslmode", "disable")
	connectionURL.RawQuery = query.Encode()
	return connectionURL.String()
}

func envString(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return strings.TrimSpace(value)
	}
	return fallback
}

func envStringSlice(key string, fallback []string) []string {
	value, ok := os.LookupEnv(key)
	if !ok {
		return append([]string(nil), fallback...)
	}
	items := strings.Split(value, ",")
	result := make([]string, 0, len(items))
	for _, item := range items {
		if item = strings.TrimSpace(item); item != "" {
			result = append(result, item)
		}
	}
	return result
}

func envBool(key string, fallback bool) (bool, error) {
	value, ok := os.LookupEnv(key)
	if !ok {
		return fallback, nil
	}
	parsed, err := strconv.ParseBool(strings.TrimSpace(value))
	if err != nil {
		return false, fmt.Errorf("parse %s: %w", key, err)
	}
	return parsed, nil
}

func envInt(key string, fallback int) (int, error) {
	value, ok := os.LookupEnv(key)
	if !ok {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", key, err)
	}
	return parsed, nil
}

func envInt64(key string, fallback int64) (int64, error) {
	value, ok := os.LookupEnv(key)
	if !ok {
		return fallback, nil
	}
	parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", key, err)
	}
	return parsed, nil
}

func envDuration(key string, fallback time.Duration) (time.Duration, error) {
	value, ok := os.LookupEnv(key)
	if !ok {
		return fallback, nil
	}
	parsed, err := time.ParseDuration(strings.TrimSpace(value))
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", key, err)
	}
	return parsed, nil
}
