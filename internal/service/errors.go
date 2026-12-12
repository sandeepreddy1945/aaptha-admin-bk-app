package service

import (
	"errors"
	"fmt"

	"github.com/aaptha-admin-bk-app/internal/store"
)

var (
	ErrValidation      = errors.New("validation error")
	ErrConflict        = store.ErrConflict
	ErrPartialMutation = errors.New("partial mutation")
)

func invalid(message string) error { return fmt.Errorf("%w: %s", ErrValidation, message) }
