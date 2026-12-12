package store

import (
	"fmt"
	"strings"
)

func NormalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func parseRoles(value any) ([]string, error) {
	var values []string
	switch roles := value.(type) {
	case nil:
		return nil, nil
	case string:
		values = strings.Split(roles, ",")
	case []string:
		values = roles
	case []any:
		values = make([]string, 0, len(roles))
		for _, role := range roles {
			value, ok := role.(string)
			if !ok {
				return nil, fmt.Errorf("roles must contain strings, got %T", role)
			}
			values = append(values, value)
		}
	default:
		return nil, fmt.Errorf("roles must be a string or string array, got %T", value)
	}
	parsed := make([]string, 0, len(values))
	for _, role := range values {
		if role = strings.TrimSpace(role); role != "" {
			parsed = append(parsed, role)
		}
	}
	return parsed, nil
}
