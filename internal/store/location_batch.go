package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/aaptha-admin-bk-app/internal/models"
)

// locationColumns is the number of bound parameters per location row.
const locationColumns = 11

var locationCopyColumns = []string{
	"location_id", "uid", "employee_id", "name",
	"latitude", "longitude", "accuracy_meters", "battery_status", "is_on_shift",
	"generated_at", "created_at",
}

// SaveLocations writes the whole batch with pgx CopyFrom in one transaction.
// A duplicate location id fails the COPY and rolls back the whole batch (mapped to ErrConflict).
func (s *Postgres) SaveLocations(ctx context.Context, locations []models.Location) error {
	if len(locations) == 0 {
		return nil
	}
	for _, location := range locations {
		if location.ID == "" {
			return errors.New("location id is required")
		}
	}
	conn, err := s.DB.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire location batch connection: %w", err)
	}
	defer func() { _ = conn.Close() }()

	return conn.Raw(func(driverConn any) error {
		stdlibConn, ok := driverConn.(*stdlib.Conn)
		if !ok {
			return fmt.Errorf("location batch requires the pgx driver, got %T", driverConn)
		}
		tx, err := stdlibConn.Conn().Begin(ctx)
		if err != nil {
			return fmt.Errorf("begin location batch: %w", err)
		}
		defer func() { _ = tx.Rollback(ctx) }()

		_, err = tx.CopyFrom(ctx, pgx.Identifier{"location_records"}, locationCopyColumns,
			pgx.CopyFromSlice(len(locations), func(i int) ([]any, error) {
				location := locations[i]
				if location.CreatedAt.IsZero() {
					location.CreatedAt = time.Now().UTC()
				}
				return []any{
					location.ID, location.UID, location.EmployeeID, location.Name,
					location.Lat, location.Log, location.AccuracyMeters, location.BatteryStatus, location.IsOnShift,
					location.GeneratedAt, location.CreatedAt,
				}, nil
			}))
		if err != nil {
			return mapPostgresError("copy location records", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit location batch: %w", err)
		}
		return nil
	})
}

type execContext interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// insertLocationRows inserts one multi-row statement. Every row must be inserted; a skipped row means a conflict.
func insertLocationRows(ctx context.Context, db execContext, locations []models.Location) error {
	if len(locations) == 0 {
		return nil
	}
	var query strings.Builder
	query.WriteString(`INSERT INTO location_records (
		location_id, uid, employee_id, name,
		latitude, longitude, accuracy_meters, battery_status, is_on_shift,
		generated_at, created_at
	) VALUES `)
	args := make([]any, 0, len(locations)*locationColumns)
	for i, location := range locations {
		if location.ID == "" {
			return errors.New("location id is required")
		}
		if location.CreatedAt.IsZero() {
			location.CreatedAt = time.Now().UTC()
		}
		if i > 0 {
			query.WriteString(",")
		}
		query.WriteString("(")
		for j := 0; j < locationColumns; j++ {
			if j > 0 {
				query.WriteString(",")
			}
			fmt.Fprintf(&query, "$%d", i*locationColumns+j+1)
		}
		query.WriteString(")")
		args = append(args,
			location.ID, location.UID, location.EmployeeID, location.Name,
			location.Lat, location.Log, location.AccuracyMeters, location.BatteryStatus, location.IsOnShift,
			location.GeneratedAt, location.CreatedAt)
	}
	query.WriteString(" ON CONFLICT DO NOTHING")

	result, err := db.ExecContext(ctx, query.String(), args...)
	if err != nil {
		return mapPostgresError("create location records", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check inserted location records: %w", err)
	}
	if count != int64(len(locations)) {
		return ErrConflict
	}
	return nil
}
