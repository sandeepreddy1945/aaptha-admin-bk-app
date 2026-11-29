package remotecfg

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	firebaseRemoteConfig "firebase.google.com/go/v4/remoteconfig"
)

var DefaultParameters = map[string]any{
	"organization_name":              "Aaptha",
	"organization_description":       "",
	"chatbot_title":                  "Ask Aaptha Elder Care",
	"chatbot_page_description":       "Chat with the Aaptha Elder Care assistant.",
	"chatbot_welcome_description":    "Welcome to Aaptha Elder Care. Ask a question and I’ll help you find the information you need.",
	"chatbot_initial_questions":      "[\"What can you help me with?\",\"Present the monthly performance graph.\",\"Use an available MCP tool to inspect the current context.\",\"Summarize the information I provide in a file.\"]",
	"dashboard_description":          "Your account is signed in and ready. Review your profile and authentication details below.",
	"profile_description":            "Update your personal and contact details. Employee ID and Aadhaar are read-only.",
	"profile_cache_ttl_hours":        "6",
	"notifications_description":      "Review new user access requests.",
	"notifications_page_description": "Review Aaptha Elder Care user access requests.",
	"maps_description":               "",
}

type Snapshot struct {
	Parameters map[string]string `json:"parameters"`
	Source     string            `json:"source"`
	FetchedAt  time.Time         `json:"fetchedAt,omitempty"`
}

type Service struct {
	client   *firebaseRemoteConfig.Client
	enabled  bool
	cacheTTL time.Duration
	keys     []string
	defaults map[string]any

	mu        sync.Mutex
	template  *firebaseRemoteConfig.ServerTemplate
	fetchedAt time.Time
}

func New(client *firebaseRemoteConfig.Client, enabled bool, cacheTTL time.Duration, keys []string) *Service {
	if cacheTTL <= 0 {
		cacheTTL = 15 * time.Minute
	}
	defaults := make(map[string]any, len(DefaultParameters)+len(keys))
	for key, value := range DefaultParameters {
		defaults[key] = value
	}
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key != "" {
			if _, exists := defaults[key]; !exists {
				defaults[key] = ""
			}
		}
	}
	return &Service{
		client:   client,
		enabled:  enabled,
		cacheTTL: cacheTTL,
		keys:     uniqueKeys(keys),
		defaults: defaults,
	}
}

func (s *Service) Get(ctx context.Context, evaluationContext map[string]any) (Snapshot, error) {
	if !s.enabled || s.client == nil {
		return s.defaultSnapshot("disabled"), nil
	}

	s.mu.Lock()
	if s.template == nil || time.Since(s.fetchedAt) >= s.cacheTTL {
		template, err := s.client.GetServerTemplate(ctx, s.defaults)
		if err != nil {
			if s.template == nil {
				s.mu.Unlock()
				return s.defaultSnapshot("default"), fmt.Errorf("fetch Firebase Remote Config server template: %w", err)
			}
			cachedTemplate := s.template
			fetchedAt := s.fetchedAt
			s.mu.Unlock()
			return s.evaluate(cachedTemplate, fetchedAt, "stale", evaluationContext)
		}
		s.template = template
		s.fetchedAt = time.Now().UTC()
	}
	template := s.template
	fetchedAt := s.fetchedAt
	s.mu.Unlock()

	return s.evaluate(template, fetchedAt, "server-template", evaluationContext)
}

func (s *Service) evaluate(template *firebaseRemoteConfig.ServerTemplate, fetchedAt time.Time, source string, evaluationContext map[string]any) (Snapshot, error) {
	config, err := template.Evaluate(evaluationContext)
	if err != nil {
		return s.defaultSnapshot("default"), fmt.Errorf("evaluate Firebase Remote Config server template: %w", err)
	}
	parameters := make(map[string]string, len(s.keys))
	for _, key := range s.keys {
		parameters[key] = config.GetString(key)
	}
	return Snapshot{Parameters: parameters, Source: source, FetchedAt: fetchedAt}, nil
}

func (s *Service) defaultSnapshot(source string) Snapshot {
	parameters := make(map[string]string, len(s.keys))
	for _, key := range s.keys {
		value, ok := s.defaults[key]
		if !ok {
			parameters[key] = ""
			continue
		}
		parameters[key] = fmt.Sprint(value)
	}
	return Snapshot{Parameters: parameters, Source: source}
}

func uniqueKeys(keys []string) []string {
	unique := make([]string, 0, len(keys))
	seen := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		unique = append(unique, key)
	}
	return unique
}
