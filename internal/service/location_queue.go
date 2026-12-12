package service

import (
	"context"
	"time"

	"github.com/aaptha-admin-bk-app/internal/models"
)

// LocationPublisher sends location records to the message stream.
type LocationPublisher interface {
	PublishLocations(context.Context, []models.Location) error
}

// LocationQueue publishes location records to the message stream instead of writing them to the database.
type LocationQueue struct {
	publisher LocationPublisher
}

func NewLocationQueue(publisher LocationPublisher) *LocationQueue {
	return &LocationQueue{publisher: publisher}
}

// Enqueue validates one record and publishes it.
func (q *LocationQueue) Enqueue(ctx context.Context, location models.Location) error {
	if err := validateLocation(&location); err != nil {
		return err
	}
	if location.ID == "" {
		id, err := newLocationID()
		if err != nil {
			return err
		}
		location.ID = id
	}
	location.CreatedAt = time.Now().UTC()
	return q.publisher.PublishLocations(ctx, []models.Location{location})
}

// EnqueueMany skips invalid records with a warning and publishes the valid ones.
func (q *LocationQueue) EnqueueMany(ctx context.Context, batch []models.Location) error {
	prepared, err := prepareBatch(batch)
	if err != nil {
		return err
	}
	return q.publisher.PublishLocations(ctx, prepared)
}
