package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/aaptha-admin-bk-app/internal/logging"
	"github.com/aaptha-admin-bk-app/internal/models"
)

type LocationRepository interface {
	ListLocations(context.Context, int, int) ([]models.Location, int64, error)
	ListLocationsByEmployeeID(context.Context, string, int, int) ([]models.Location, int64, error)
	SaveLocation(context.Context, models.Location) error
	SaveLocations(context.Context, []models.Location) error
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

func (s *Locations) mirrorSave(ctx context.Context, location models.Location) error {
	if s.mirror == nil {
		return nil
	}
	return s.mirror.SaveLocation(ctx, location)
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
	if err := s.repository.SaveLocation(ctx, location); err != nil {
		return models.Location{}, err
	}
	if err := s.mirrorSave(ctx, location); err != nil {
		return location, fmt.Errorf("%w: PostgreSQL location was created but TimescaleDB mirroring failed: %v", ErrPartialMutation, err)
	}
	return location, nil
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
	if len(location.Name) > 200 {
		return invalid("location name exceeds the allowed length")
	}
	return nil
}

const (
	maxLocationPageSize = 100
)

// LocationPage is one page of an employee's location history.
type LocationPage struct {
	Locations []models.Location
	Page      int
	PageSize  int
	Total     int64
}

// List returns one page of location records across all employees, newest first.
func (s *Locations) List(ctx context.Context, page, pageSize int) (LocationPage, error) {
	if page < 1 {
		return LocationPage{}, invalid("page must be at least 1")
	}
	if pageSize < 1 || pageSize > maxLocationPageSize {
		return LocationPage{}, invalid(fmt.Sprintf("pageSize must be between 1 and %d", maxLocationPageSize))
	}
	locations, total, err := s.repository.ListLocations(ctx, pageSize, (page-1)*pageSize)
	if err != nil {
		return LocationPage{}, err
	}
	return LocationPage{Locations: locations, Page: page, PageSize: pageSize, Total: total}, nil
}

// ListByEmployeeID returns one page of location records for an employee, newest first.
func (s *Locations) ListByEmployeeID(ctx context.Context, employeeID string, page, pageSize int) (LocationPage, error) {
	employeeID = strings.TrimSpace(employeeID)
	if employeeID == "" {
		return LocationPage{}, invalid("employee id is required")
	}
	if page < 1 {
		return LocationPage{}, invalid("page must be at least 1")
	}
	if pageSize < 1 || pageSize > maxLocationPageSize {
		return LocationPage{}, invalid(fmt.Sprintf("pageSize must be between 1 and %d", maxLocationPageSize))
	}
	locations, total, err := s.repository.ListLocationsByEmployeeID(ctx, employeeID, pageSize, (page-1)*pageSize)
	if err != nil {
		return LocationPage{}, err
	}
	return LocationPage{Locations: locations, Page: page, PageSize: pageSize, Total: total}, nil
}

// maxLocationBatchSize caps how many location records one bulk create request may carry.
const maxLocationBatchSize = 500

// CreateMany skips invalid records with a warning, saves the valid ones in one batched insert, then mirrors them in one call.
func (s *Locations) CreateMany(ctx context.Context, batch []models.Location) ([]models.Location, error) {
	created, err := prepareBatch(batch)
	if err != nil {
		return nil, err
	}
	if err := s.repository.SaveLocations(ctx, created); err != nil {
		return nil, err
	}
	if s.mirror != nil {
		if err := s.mirror.SaveLocations(ctx, created); err != nil {
			return created, fmt.Errorf("%w: PostgreSQL locations were created but TimescaleDB mirroring failed: %v", ErrPartialMutation, err)
		}
	}
	return created, nil
}

// prepareBatch checks the batch size, skips invalid records with a warning, and assigns ids and created times to the rest.
func prepareBatch(batch []models.Location) ([]models.Location, error) {
	if len(batch) == 0 {
		return nil, invalid("at least one location is required")
	}
	if len(batch) > maxLocationBatchSize {
		return nil, invalid(fmt.Sprintf("at most %d locations can be created per request", maxLocationBatchSize))
	}
	prepared := make([]models.Location, 0, len(batch))
	for i := range batch {
		location := batch[i]
		if err := validateLocation(&location); err != nil {
			logging.Warnf("skipping invalid location at index %d (uid=%q): %v", i, batch[i].UID, err)
			continue
		}
		if location.ID == "" {
			id, err := newLocationID()
			if err != nil {
				return nil, err
			}
			location.ID = id
		}
		location.CreatedAt = time.Now().UTC()
		prepared = append(prepared, location)
	}
	if len(prepared) == 0 {
		return nil, invalid("no valid locations in the batch")
	}
	return prepared, nil
}

func newLocationID() (string, error) {
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return "", fmt.Errorf("generate location id: %w", err)
	}
	return hex.EncodeToString(id), nil
}
