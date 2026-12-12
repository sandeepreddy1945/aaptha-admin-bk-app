package store

import (
	"context"
	"fmt"

	"github.com/aaptha-admin-bk-app/internal/models"
)

// ListLocations returns one page of location records across all employees, newest first,
// along with the total number of records.
func (s *Postgres) ListLocations(ctx context.Context, limit, offset int) ([]models.Location, int64, error) {
	var total int64
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM location_records`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count PostgreSQL location records: %w", err)
	}
	rows, err := s.DB.QueryContext(ctx, `
		SELECT location_id, uid, employee_id, name,
			latitude, longitude, accuracy_meters, battery_status, is_on_shift,
			generated_at, created_at
		FROM location_records
		ORDER BY generated_at DESC, location_id DESC
		LIMIT $1 OFFSET $2
	`, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list PostgreSQL location records: %w", err)
	}
	defer rows.Close()

	locations := make([]models.Location, 0, limit)
	for rows.Next() {
		location, err := scanLocation(rows)
		if err != nil {
			return nil, 0, err
		}
		locations = append(locations, location)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate PostgreSQL location records: %w", err)
	}
	return locations, total, nil
}

// ListLocationsByEmployeeID returns one page of an employee's location records, newest first,
// along with the total number of records for that employee.
func (s *Postgres) ListLocationsByEmployeeID(ctx context.Context, employeeID string, limit, offset int) ([]models.Location, int64, error) {
	var total int64
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM location_records WHERE employee_id = $1`, employeeID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count PostgreSQL location records for employee: %w", err)
	}
	rows, err := s.DB.QueryContext(ctx, `
		SELECT location_id, uid, employee_id, name,
			latitude, longitude, accuracy_meters, battery_status, is_on_shift,
			generated_at, created_at
		FROM location_records
		WHERE employee_id = $1
		ORDER BY generated_at DESC, location_id DESC
		LIMIT $2 OFFSET $3
	`, employeeID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list PostgreSQL location records for employee: %w", err)
	}
	defer rows.Close()

	locations := make([]models.Location, 0, limit)
	for rows.Next() {
		location, err := scanLocation(rows)
		if err != nil {
			return nil, 0, err
		}
		locations = append(locations, location)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate PostgreSQL location records: %w", err)
	}
	return locations, total, nil
}
