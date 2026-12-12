package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aaptha-admin-bk-app/internal/models"
	"github.com/aaptha-admin-bk-app/internal/store"
)

type LocationRepository interface {
	ListLocations(context.Context) ([]models.Location, error)
	GetLocation(context.Context, string) (models.Location, error)
	SaveLocation(context.Context, models.Location, bool) error
	DeleteLocation(context.Context, string) error
}

type Locations struct {
	repository LocationRepository
	mirror     LocationRepository
}

func NewLocations(repository LocationRepository, mirrors ...LocationRepository) *Locations {
	var mirror LocationRepository
	if len(mirrors) > 0 {
		mirror = mirrors[0]
	}
	return &Locations{repository: repository, mirror: mirror}
}

func (s *Locations) mirrorSave(ctx context.Context, location models.Location, create bool) error {
	if s.mirror == nil {
		return nil
	}
	if err := s.mirror.SaveLocation(ctx, location, create); err != nil {
		if !create && errors.Is(err, store.ErrNotFound) {
			return s.mirror.SaveLocation(ctx, location, true)
		}
		return err
	}
	return nil
}

func (s *Locations) SyncAllMirror(ctx context.Context) error {
	if s.mirror == nil {
		return nil
	}
	locations, err := s.repository.ListLocations(ctx)
	if err != nil {
		return fmt.Errorf("list PostgreSQL locations for TimescaleDB sync: %w", err)
	}
	for _, location := range locations {
		if err := s.mirror.SaveLocation(ctx, location, true); err != nil {
			return fmt.Errorf("mirror PostgreSQL location %q to TimescaleDB: %w", location.ID, err)
		}
	}
	return nil
}

func (s *Locations) List(ctx context.Context) ([]models.Location, error) {
	return s.repository.ListLocations(ctx)
}

func (s *Locations) Get(ctx context.Context, id string) (models.Location, error) {
	if strings.TrimSpace(id) == "" {
		return models.Location{}, invalid("location id is required")
	}
	return s.repository.GetLocation(ctx, id)
}

func (s *Locations) Create(ctx context.Context, location models.Location) (models.Location, error) {
	if err := validateLocation(&location); err != nil {
		return models.Location{}, err
	}
	if location.ID == "" {
		id := make([]byte, 16)
		if _, err := rand.Read(id); err != nil {
			return models.Location{}, fmt.Errorf("generate location id: %w", err)
		}
		location.ID = hex.EncodeToString(id)
	}
	location.CreatedAt = time.Now().UTC()
	if err := s.repository.SaveLocation(ctx, location, true); err != nil {
		return models.Location{}, err
	}
	if err := s.mirrorSave(ctx, location, true); err != nil {
		return location, fmt.Errorf("%w: PostgreSQL location was created but TimescaleDB mirroring failed: %v", ErrPartialMutation, err)
	}
	return location, nil
}

func (s *Locations) Update(ctx context.Context, id string, location models.Location) (models.Location, error) {
	if strings.TrimSpace(id) == "" {
		return models.Location{}, invalid("location id is required")
	}
	current, err := s.repository.GetLocation(ctx, id)
	if err != nil {
		return models.Location{}, err
	}
	location.ID = id
	location.CreatedAt = current.CreatedAt
	if err := validateLocation(&location); err != nil {
		return models.Location{}, err
	}
	location.UpdatedAt = time.Now().UTC()
	if err := s.repository.SaveLocation(ctx, location, false); err != nil {
		return models.Location{}, err
	}
	if err := s.mirrorSave(ctx, location, false); err != nil {
		return location, fmt.Errorf("%w: PostgreSQL location was updated but TimescaleDB mirroring failed: %v", ErrPartialMutation, err)
	}
	return location, nil
}

func (s *Locations) Delete(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return invalid("location id is required")
	}
	if err := s.repository.DeleteLocation(ctx, id); err != nil {
		return err
	}
	if s.mirror != nil {
		if err := s.mirror.DeleteLocation(ctx, id); err != nil {
			return fmt.Errorf("%w: PostgreSQL location was deleted but TimescaleDB mirroring failed: %v", ErrPartialMutation, err)
		}
	}
	return nil
}

func validateLocation(location *models.Location) error {
	location.UID = strings.TrimSpace(location.UID)
	location.EmployeeID = strings.TrimSpace(location.EmployeeID)
	if location.UID == "" {
		return invalid("uid is required")
	}
	if location.Lat < -90 || location.Lat > 90 {
		return invalid("lat must be between -90 and 90")
	}
	if location.Log < -180 || location.Log > 180 {
		return invalid("log must be between -180 and 180")
	}
	if location.AccuracyMeters < 0 || location.AccuracyMeters > 100000 {
		return invalid("accuracyMeters must be between 0 and 100000")
	}
	if location.BatteryStatus < 0 || location.BatteryStatus > 100 {
		return invalid("batteryStatus must be between 0 and 100")
	}
	if location.GeneratedAt.IsZero() {
		location.GeneratedAt = time.Now().UTC()
	}
	if location.GeneratedAt.After(time.Now().Add(5 * time.Minute)) {
		return invalid("generatedAt cannot be more than five minutes in the future")
	}
	if len(location.Name) > 200 || len(location.Email) > 254 || len(location.Phone) > 24 || len(location.Role) > 128 {
		return invalid("location metadata exceeds the allowed length")
	}
	return nil
}
