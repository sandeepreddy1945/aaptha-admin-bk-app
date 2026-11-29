package service

import (
	"context"
	"regexp"
	"strings"
)

type PublicIDRepository interface {
	GeneratePublicID(context.Context, string) (string, error)
}

type Identifiers struct {
	repository PublicIDRepository
}

var publicIDPrefixPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}$`)

func NewIdentifiers(repository PublicIDRepository) *Identifiers {
	return &Identifiers{repository: repository}
}

func (s *Identifiers) Generate(ctx context.Context, prefix string) (string, error) {
	prefix = strings.ToUpper(strings.TrimSpace(prefix))
	if !publicIDPrefixPattern.MatchString(prefix) {
		return "", invalid("prefix must be 2 to 10 letters or digits and start with a letter")
	}
	return s.repository.GeneratePublicID(ctx, prefix)
}

func validatePublicID(value, expectedPrefix string) error {
	parts := strings.Split(value, "-")
	if len(parts) != 2 || parts[0] != expectedPrefix || len(parts[1]) < 3 {
		return invalid("publicId must use the " + expectedPrefix + " prefix and at least three digits")
	}
	for _, digit := range parts[1] {
		if digit < '0' || digit > '9' {
			return invalid("publicId must use the " + expectedPrefix + " prefix and at least three digits")
		}
	}
	return nil
}
