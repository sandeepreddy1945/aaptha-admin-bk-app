package store

import "errors"

var (
	ErrNotFound               = errors.New("record not found")
	ErrConflict               = errors.New("record already exists")
	ErrRequirementsIncomplete = errors.New("onboarding requirements incomplete")
)
