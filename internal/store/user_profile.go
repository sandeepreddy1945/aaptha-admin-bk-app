package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/aaptha-admin-bk-app/internal/models"
)

const userProfileColumns = `id, emp_id, casdoor_id, user_name, org, full_name, email, phone_number, is_admin, is_deactivated, deactive_ts, create_ts, updated_ts`

// SyncUserProfile updates the user_profile row keyed by casdoor_id, or inserts it when missing.
// emp_id is generated only on insert, so repeated syncs do not consume the emp_id sequence.
func (s *Postgres) SyncUserProfile(ctx context.Context, record models.UserProfileRecord) (models.UserProfileRecord, error) {
	updated, err := s.updateUserProfile(ctx, record)
	if err == nil {
		return updated, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return models.UserProfileRecord{}, fmt.Errorf("update user profile: %w", err)
	}
	inserted, err := s.insertUserProfile(ctx, record)
	if err != nil {
		return models.UserProfileRecord{}, fmt.Errorf("insert user profile: %w", err)
	}
	return inserted, nil
}

func (s *Postgres) updateUserProfile(ctx context.Context, r models.UserProfileRecord) (models.UserProfileRecord, error) {
	row := s.DB.QueryRowContext(ctx, `
		UPDATE user_profile SET
			user_name = $2,
			org = $3,
			full_name = $4,
			email = $5,
			phone_number = $6,
			is_admin = $7,
			is_deactivated = $8,
			deactive_ts = CASE WHEN $8 THEN COALESCE($9::timestamptz, deactive_ts, now()) ELSE NULL END,
			updated_ts = now()
		WHERE casdoor_id = $1
		RETURNING `+userProfileColumns,
		r.CasdoorID, r.UserName, r.Org, r.FullName, r.Email, r.PhoneNumber, r.IsAdmin, r.IsDeactivated, r.DeactiveTS,
	)
	return scanUserProfile(row)
}

func (s *Postgres) insertUserProfile(ctx context.Context, r models.UserProfileRecord) (models.UserProfileRecord, error) {
	row := s.DB.QueryRowContext(ctx, `
		INSERT INTO user_profile (casdoor_id, user_name, org, full_name, email, phone_number, is_admin, is_deactivated, deactive_ts)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, CASE WHEN $8 THEN COALESCE($9::timestamptz, now()) ELSE NULL END)
		RETURNING `+userProfileColumns,
		r.CasdoorID, r.UserName, r.Org, r.FullName, r.Email, r.PhoneNumber, r.IsAdmin, r.IsDeactivated, r.DeactiveTS,
	)
	return scanUserProfile(row)
}

func scanUserProfile(row rowScanner) (models.UserProfileRecord, error) {
	var record models.UserProfileRecord
	var deactiveTS sql.NullTime
	err := row.Scan(
		&record.ID, &record.EmpID, &record.CasdoorID, &record.UserName, &record.Org, &record.FullName,
		&record.Email, &record.PhoneNumber, &record.IsAdmin, &record.IsDeactivated, &deactiveTS,
		&record.CreateTS, &record.UpdatedTS,
	)
	if err != nil {
		return models.UserProfileRecord{}, err
	}
	if deactiveTS.Valid {
		value := deactiveTS.Time
		record.DeactiveTS = &value
	}
	return record, nil
}

// GetUserProfileByCasdoorID returns the user_profile row for a Casdoor user id, or ErrNotFound.
func (s *Postgres) GetUserProfileByCasdoorID(ctx context.Context, casdoorID string) (models.UserProfileRecord, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+userProfileColumns+` FROM user_profile WHERE casdoor_id = $1`, casdoorID)
	record, err := scanUserProfile(row)
	if errors.Is(err, sql.ErrNoRows) {
		return models.UserProfileRecord{}, ErrNotFound
	}
	if err != nil {
		return models.UserProfileRecord{}, fmt.Errorf("load user profile: %w", err)
	}
	return record, nil
}

// GetUserProfileByEmpID returns the user_profile row for an employee id (EMP-00001), or ErrNotFound.
func (s *Postgres) GetUserProfileByEmpID(ctx context.Context, empID string) (models.UserProfileRecord, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+userProfileColumns+` FROM user_profile WHERE emp_id = $1`, empID)
	record, err := scanUserProfile(row)
	if errors.Is(err, sql.ErrNoRows) {
		return models.UserProfileRecord{}, ErrNotFound
	}
	if err != nil {
		return models.UserProfileRecord{}, fmt.Errorf("load user profile by employee id: %w", err)
	}
	return record, nil
}

// ListEmployeeDirectory returns name, uid and employee id for every user_profile row, ordered by employee id.
// The name is full_name, falling back to user_name when full_name is empty.
func (s *Postgres) ListEmployeeDirectory(ctx context.Context) ([]models.EmployeeDirectoryEntry, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT COALESCE(NULLIF(full_name, ''), user_name), casdoor_id, emp_id
		FROM user_profile
		ORDER BY emp_id
	`)
	if err != nil {
		return nil, fmt.Errorf("list employee directory: %w", err)
	}
	defer rows.Close()

	entries := make([]models.EmployeeDirectoryEntry, 0)
	for rows.Next() {
		var entry models.EmployeeDirectoryEntry
		if err := rows.Scan(&entry.Name, &entry.UID, &entry.EmployeeID); err != nil {
			return nil, fmt.Errorf("scan employee directory entry: %w", err)
		}
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate employee directory: %w", err)
	}
	return entries, nil
}

// ListUserProfiles returns one page of user_profile rows ordered by id, along with the total row count.
func (s *Postgres) ListUserProfiles(ctx context.Context, limit, offset int) ([]models.UserProfileRecord, int64, error) {
	var total int64
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM user_profile`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count user profiles: %w", err)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+userProfileColumns+` FROM user_profile ORDER BY id LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list user profiles: %w", err)
	}
	defer rows.Close()

	records := make([]models.UserProfileRecord, 0, limit)
	for rows.Next() {
		record, err := scanUserProfile(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan user profile: %w", err)
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate user profiles: %w", err)
	}
	return records, total, nil
}
