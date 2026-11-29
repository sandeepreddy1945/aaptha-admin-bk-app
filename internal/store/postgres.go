package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/aaptha-admin-bk-app/internal/config"
	"github.com/aaptha-admin-bk-app/internal/models"
)

type Postgres struct {
	DB        *sql.DB
	timescale bool
}

type Timescale struct {
	Postgres
}

func NewPostgres(ctx context.Context, cfg config.Config) (*Postgres, error) {
	if strings.TrimSpace(cfg.DatabaseURL) == "" {
		return nil, errors.New("AAPTHA_DATABASE_URL or AAPTHA_POSTGRES_PASSWORD is required for PostgreSQL storage")
	}
	db, err := openDatabase(ctx, cfg.DatabaseURL, "PostgreSQL")
	if err != nil {
		return nil, err
	}
	return &Postgres{DB: db}, nil
}

func NewTimescale(ctx context.Context, cfg config.Config) (*Timescale, error) {
	if strings.TrimSpace(cfg.TimescaleURL) == "" {
		return nil, errors.New("AAPTHA_TIMESCALE_DATABASE_URL or POSTGRES_PASSWORD is required for TimescaleDB storage")
	}
	db, err := openDatabase(ctx, cfg.TimescaleURL, "TimescaleDB")
	if err != nil {
		return nil, err
	}
	return &Timescale{Postgres: Postgres{DB: db, timescale: true}}, nil
}

func openDatabase(ctx context.Context, databaseURL, name string) (*sql.DB, error) {
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, fmt.Errorf("open %s connection: %w", name, err)
	}
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)

	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("connect to %s: %w", name, err)
	}
	return db, nil
}

func (s *Postgres) Close() error { return s.DB.Close() }

func nullableTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value
}

func profileRole(user models.UserProfile) string {
	if role := strings.TrimSpace(user.Role); role != "" {
		return role
	}
	roles := make([]string, 0, len(user.Roles))
	for _, role := range user.Roles {
		if role = strings.TrimSpace(role); role != "" {
			roles = append(roles, role)
		}
	}
	if len(roles) > 0 {
		return strings.Join(roles, ",")
	}
	return "employee"
}

const userColumns = `user_id, public_id, email_id, uid, email, first_name, middle_name, last_name, alternate_email,
	primary_phone, secondary_phone, phone_number, address, employee_id, aadhaar_number, role,
	account_status, employment_status, previous_account_status, display_name, photo_url, providers,
	firestore_created_at, firestore_updated_at, deactivated_at, activated_at`

func (s *Postgres) ListUsers(ctx context.Context) ([]models.UserProfile, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+userColumns+` FROM user_profiles ORDER BY user_id`)
	if err != nil {
		return nil, fmt.Errorf("list PostgreSQL user profiles: %w", err)
	}
	defer rows.Close()
	users := make([]models.UserProfile, 0)
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate PostgreSQL user profiles: %w", err)
	}
	return users, nil
}

func (s *Postgres) GetUser(ctx context.Context, emailID string) (models.UserProfile, error) {
	return s.getUser(ctx, `WHERE email_id = $1`, NormalizeEmail(emailID))
}

func (s *Postgres) GetUserByID(ctx context.Context, id int64) (models.UserProfile, error) {
	return s.getUser(ctx, `WHERE user_id = $1`, id)
}

func (s *Postgres) GeneratePublicID(ctx context.Context, prefix string) (string, error) {
	var publicID string
	if err := s.DB.QueryRowContext(ctx, `SELECT next_entity_public_id($1)`, prefix).Scan(&publicID); err != nil {
		return "", fmt.Errorf("generate prefixed public ID: %w", err)
	}
	return publicID, nil
}

func (s *Postgres) GetUserByUID(ctx context.Context, uid string) (models.UserProfile, error) {
	return s.getUser(ctx, `WHERE uid = $1`, strings.TrimSpace(uid))
}

func (s *Postgres) GetUserByEmployeeID(ctx context.Context, employeeID string) (models.UserProfile, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+userColumns+` FROM user_profiles WHERE employee_id = $1 ORDER BY email_id LIMIT 2`, strings.TrimSpace(employeeID))
	if err != nil {
		return models.UserProfile{}, fmt.Errorf("find PostgreSQL user by employee ID: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return models.UserProfile{}, fmt.Errorf("iterate PostgreSQL employee profiles: %w", err)
		}
		return models.UserProfile{}, ErrNotFound
	}
	user, err := scanUser(rows)
	if err != nil {
		return models.UserProfile{}, err
	}
	if rows.Next() {
		return models.UserProfile{}, ErrConflict
	}
	if err := rows.Err(); err != nil {
		return models.UserProfile{}, fmt.Errorf("iterate PostgreSQL employee profiles: %w", err)
	}
	return user, nil
}

func (s *Postgres) getUser(ctx context.Context, where string, value any) (models.UserProfile, error) {
	user, err := scanUser(s.DB.QueryRowContext(ctx, `SELECT `+userColumns+` FROM user_profiles `+where, value))
	if errors.Is(err, ErrNotFound) {
		return models.UserProfile{}, ErrNotFound
	}
	return user, err
}

func scanUser(row rowScanner) (models.UserProfile, error) {
	var user models.UserProfile
	var uid, previousStatus sql.NullString
	var providers []byte
	var firestoreCreated, firestoreUpdated, deactivatedAt, activatedAt sql.NullTime
	err := row.Scan(
		&user.ID, &user.PublicID, &user.EmailID, &uid, &user.Email, &user.FirstName, &user.MiddleName, &user.LastName,
		&user.AlternateEmail, &user.PrimaryPhone, &user.SecondaryPhone, &user.PhoneNumber,
		&user.Address, &user.EmployeeID, &user.AadhaarNumber, &user.Role, &user.AccountStatus,
		&user.EmploymentStatus, &previousStatus, &user.DisplayName, &user.PhotoURL, &providers,
		&firestoreCreated, &firestoreUpdated, &deactivatedAt, &activatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return models.UserProfile{}, ErrNotFound
		}
		return models.UserProfile{}, fmt.Errorf("scan PostgreSQL user profile: %w", err)
	}
	user.UID = uid.String
	user.PreviousAccountStatus = previousStatus.String
	user.Roles, _ = parseFirestoreRoles(user.Role)
	if len(providers) > 0 {
		if err := json.Unmarshal(providers, &user.Providers); err != nil {
			return models.UserProfile{}, fmt.Errorf("decode PostgreSQL user providers: %w", err)
		}
	}
	if firestoreCreated.Valid {
		user.CreatedAt = firestoreCreated.Time
	}
	if firestoreUpdated.Valid {
		user.UpdatedAt = firestoreUpdated.Time
	}
	if deactivatedAt.Valid {
		user.DeactivatedAt = deactivatedAt.Time
	}
	if activatedAt.Valid {
		user.ActivatedAt = activatedAt.Time
	}
	return user, nil
}

func (s *Postgres) insertProfile(ctx context.Context, user models.UserProfile, conflictBehavior string) error {
	user.EmailID = NormalizeEmail(user.EmailID)
	if user.Email == "" {
		user.Email = user.EmailID
	}
	if user.CreatedAt.IsZero() {
		user.CreatedAt = time.Now().UTC()
	}
	if user.UpdatedAt.IsZero() {
		user.UpdatedAt = user.CreatedAt
	}
	if user.Providers == nil {
		user.Providers = []string{}
	}
	providers, err := json.Marshal(user.Providers)
	if err != nil {
		return fmt.Errorf("encode user providers for PostgreSQL: %w", err)
	}
	query := `INSERT INTO user_profiles (
		email_id, uid, email, first_name, middle_name, last_name, alternate_email,
		primary_phone, secondary_phone, phone_number, address, employee_id, aadhaar_number, role,
		account_status, employment_status, previous_account_status, display_name, photo_url, providers,
		firestore_created_at, firestore_updated_at, deactivated_at, activated_at, last_synced_at, public_id
	) VALUES (
		$1, NULLIF($2, ''), NULLIF($3, ''), $4, $5, $6, $7, $8, $9, $10, $11, $12, $13,
		COALESCE(NULLIF($14, ''), 'employee'), COALESCE(NULLIF($15, ''), 'approved'), COALESCE(NULLIF($16, ''), 'active'), NULLIF($17, ''),
		$18, $19, $20::jsonb, $21, $22,
		COALESCE($23, CASE WHEN COALESCE(NULLIF($16, ''), 'active') = 'deactivated' THEN now() ELSE NULL END),
		$24, now(), NULLIF($25, '')
	)` + conflictBehavior
	_, err = s.DB.ExecContext(ctx, query,
		NormalizeEmail(user.EmailID), user.UID, user.Email, user.FirstName, user.MiddleName, user.LastName,
		user.AlternateEmail, user.PrimaryPhone, user.SecondaryPhone, user.PhoneNumber, user.Address,
		user.EmployeeID, user.AadhaarNumber, profileRole(user), user.AccountStatus, user.EmploymentStatus,
		user.PreviousAccountStatus, user.DisplayName, user.PhotoURL, string(providers),
		user.CreatedAt, user.UpdatedAt, nullableTime(user.DeactivatedAt), nullableTime(user.ActivatedAt), user.PublicID)
	if err != nil {
		return mapPostgresError("save PostgreSQL user profile", err)
	}
	return nil
}

func (s *Postgres) ImportLegacyUser(ctx context.Context, user models.UserProfile) error {
	return s.insertProfile(ctx, user, ` ON CONFLICT (email_id) DO NOTHING`)
}

func (s *Postgres) CreateUser(ctx context.Context, user models.UserProfile) error {
	user.EmailID = NormalizeEmail(user.EmailID)
	if err := s.insertProfile(ctx, user, `
		ON CONFLICT (email_id) DO UPDATE SET uid = COALESCE(user_profiles.uid, EXCLUDED.uid)
		WHERE EXCLUDED.uid IS NOT NULL
		  AND (user_profiles.uid IS NULL OR user_profiles.uid = EXCLUDED.uid)`); err != nil {
		return err
	}
	stored, err := s.GetUser(ctx, user.EmailID)
	if err != nil {
		return err
	}
	if stored.UID != user.UID {
		return ErrConflict
	}
	return nil
}

func (s *Postgres) UpdateUser(ctx context.Context, user models.UserProfile) error {
	user.EmailID = NormalizeEmail(user.EmailID)
	if user.UpdatedAt.IsZero() {
		user.UpdatedAt = time.Now().UTC()
	}
	result, err := s.DB.ExecContext(ctx, `UPDATE user_profiles SET
		first_name = $2, middle_name = $3, last_name = $4, alternate_email = $5,
		primary_phone = $6, secondary_phone = $7, phone_number = $8, address = $9,
		employee_id = $10, aadhaar_number = $11, role = $12,
		account_status = COALESCE(NULLIF($13, ''), account_status),
		employment_status = COALESCE(NULLIF($14, ''), employment_status),
		previous_account_status = NULLIF($15, ''), display_name = $16, photo_url = $17,
		providers = $18::jsonb, firestore_updated_at = $19,
		deactivated_at = COALESCE($20, deactivated_at), activated_at = COALESCE($21, activated_at),
		last_synced_at = now(), record_updated_at = now()
		WHERE email_id = $1`, user.EmailID, user.FirstName, user.MiddleName, user.LastName,
		user.AlternateEmail, user.PrimaryPhone, user.SecondaryPhone, user.PhoneNumber, user.Address,
		user.EmployeeID, user.AadhaarNumber, profileRole(user), user.AccountStatus, user.EmploymentStatus,
		user.PreviousAccountStatus, user.DisplayName, user.PhotoURL, jsonString(user.Providers), user.UpdatedAt,
		nullableTime(user.DeactivatedAt), nullableTime(user.ActivatedAt))
	if err != nil {
		return mapPostgresError("update PostgreSQL user profile", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check updated PostgreSQL user profile: %w", err)
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
}

func jsonString(value []string) string {
	if value == nil {
		value = []string{}
	}
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

func (s *Postgres) SetUserRole(ctx context.Context, emailID, role string) error {
	result, err := s.DB.ExecContext(ctx, `UPDATE user_profiles SET role = $2, last_synced_at = now(), record_updated_at = now() WHERE email_id = $1`, NormalizeEmail(emailID), role)
	if err != nil {
		return fmt.Errorf("save PostgreSQL user roles: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check PostgreSQL user role update: %w", err)
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Postgres) SetUserUIDIfMissing(ctx context.Context, emailID, uid string) error {
	if strings.TrimSpace(uid) == "" {
		return nil
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE user_profiles SET uid = $2 WHERE email_id = $1 AND uid IS NULL`, NormalizeEmail(emailID), uid)
	if err != nil {
		return fmt.Errorf("set missing PostgreSQL user UID: %w", err)
	}
	return nil
}

func (s *Postgres) DeleteUser(ctx context.Context, emailID string) error {
	result, err := s.DB.ExecContext(ctx, `DELETE FROM user_profiles WHERE email_id = $1`, NormalizeEmail(emailID))
	if err != nil {
		return fmt.Errorf("delete PostgreSQL user profile: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check deleted PostgreSQL user profile: %w", err)
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Postgres) BulkUpsertUsers(ctx context.Context, users []models.UserProfile) error {
	for _, user := range users {
		user.EmailID = NormalizeEmail(user.EmailID)
		if err := s.insertProfile(ctx, user, ` ON CONFLICT (email_id) DO UPDATE SET
			uid = COALESCE(EXCLUDED.uid, user_profiles.uid), email = EXCLUDED.email,
			first_name = EXCLUDED.first_name, middle_name = EXCLUDED.middle_name, last_name = EXCLUDED.last_name,
			alternate_email = EXCLUDED.alternate_email, primary_phone = EXCLUDED.primary_phone,
			secondary_phone = EXCLUDED.secondary_phone, phone_number = EXCLUDED.phone_number,
			address = EXCLUDED.address, employee_id = EXCLUDED.employee_id, aadhaar_number = EXCLUDED.aadhaar_number,
			account_status = EXCLUDED.account_status, employment_status = EXCLUDED.employment_status,
				role = EXCLUDED.role,
			previous_account_status = EXCLUDED.previous_account_status, display_name = EXCLUDED.display_name,
			photo_url = EXCLUDED.photo_url, providers = EXCLUDED.providers,
			firestore_created_at = COALESCE(user_profiles.firestore_created_at, EXCLUDED.firestore_created_at),
			firestore_updated_at = EXCLUDED.firestore_updated_at, deactivated_at = EXCLUDED.deactivated_at,
			activated_at = EXCLUDED.activated_at, last_synced_at = now(), record_updated_at = now()`); err != nil {
			return err
		}
	}
	return nil
}

func (s *Postgres) ListLocations(ctx context.Context) ([]models.Location, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT location_id, uid, employee_id, name, email, phone, role,
			latitude, longitude, accuracy_meters, battery_status, is_on_shift,
			shift_started_at, generated_at, created_at, updated_at
		FROM location_records
		ORDER BY generated_at DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("list PostgreSQL location records: %w", err)
	}
	defer rows.Close()

	locations := make([]models.Location, 0)
	for rows.Next() {
		location, err := scanLocation(rows)
		if err != nil {
			return nil, err
		}
		locations = append(locations, location)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate PostgreSQL location records: %w", err)
	}
	return locations, nil
}

func (s *Postgres) GetLocation(ctx context.Context, id string) (models.Location, error) {
	row := s.DB.QueryRowContext(ctx, `
		SELECT location_id, uid, employee_id, name, email, phone, role,
			latitude, longitude, accuracy_meters, battery_status, is_on_shift,
			shift_started_at, generated_at, created_at, updated_at
		FROM location_records
		WHERE location_id = $1
		ORDER BY generated_at DESC
		LIMIT 1
	`, id)
	location, err := scanLocation(row)
	if errors.Is(err, sql.ErrNoRows) {
		return models.Location{}, ErrNotFound
	}
	return location, err
}

func (s *Postgres) SaveLocation(ctx context.Context, location models.Location, create bool) error {
	if location.ID == "" {
		return errors.New("location id is required")
	}
	if create {
		if location.CreatedAt.IsZero() {
			location.CreatedAt = time.Now().UTC()
		}
		query := `
			INSERT INTO location_records (
				location_id, uid, employee_id, name, email, phone, role,
				latitude, longitude, accuracy_meters, battery_status, is_on_shift,
				shift_started_at, generated_at, created_at, updated_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,NULL)`
		if s.timescale {
			query += ` ON CONFLICT (location_id, generated_at) DO UPDATE SET
				uid = EXCLUDED.uid, employee_id = EXCLUDED.employee_id,
				name = EXCLUDED.name, email = EXCLUDED.email, phone = EXCLUDED.phone,
				role = EXCLUDED.role, latitude = EXCLUDED.latitude, longitude = EXCLUDED.longitude,
				accuracy_meters = EXCLUDED.accuracy_meters, battery_status = EXCLUDED.battery_status,
				is_on_shift = EXCLUDED.is_on_shift, shift_started_at = EXCLUDED.shift_started_at,
				created_at = EXCLUDED.created_at, updated_at = EXCLUDED.updated_at, record_updated_at = now()`
		} else {
			query += ` ON CONFLICT (location_id) DO NOTHING`
		}
		result, err := s.DB.ExecContext(ctx, query, location.ID, location.UID, location.EmployeeID, location.Name, location.Email,
			location.Phone, location.Role, location.Lat, location.Log, location.AccuracyMeters,
			location.BatteryStatus, location.IsOnShift, location.ShiftStartedAt,
			location.GeneratedAt, location.CreatedAt)
		if err != nil {
			return mapPostgresError("create location record", err)
		}
		count, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("check inserted location record: %w", err)
		}
		if count == 0 {
			return ErrConflict
		}
		return nil
	}

	if location.UpdatedAt.IsZero() {
		location.UpdatedAt = time.Now().UTC()
	}
	whereClause := `WHERE target.location_id = $1`
	if s.timescale {
		whereClause += ` AND target.generated_at = (
			SELECT generated_at FROM location_records
			WHERE location_id = $1 ORDER BY generated_at DESC LIMIT 1
		)`
	}
	query := `
		UPDATE location_records AS target SET
			uid = $2, employee_id = $3, name = $4, email = $5, phone = $6, role = $7,
			latitude = $8, longitude = $9, accuracy_meters = $10, battery_status = $11,
			is_on_shift = $12, shift_started_at = $13, generated_at = $14,
			updated_at = $15, record_updated_at = now()
		` + whereClause
	result, err := s.DB.ExecContext(ctx, query, location.ID, location.UID, location.EmployeeID, location.Name, location.Email,
		location.Phone, location.Role, location.Lat, location.Log, location.AccuracyMeters,
		location.BatteryStatus, location.IsOnShift, location.ShiftStartedAt,
		location.GeneratedAt, location.UpdatedAt)
	if err != nil {
		return mapPostgresError("update location record", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check updated location record: %w", err)
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Postgres) DeleteLocation(ctx context.Context, id string) error {
	result, err := s.DB.ExecContext(ctx, `DELETE FROM location_records WHERE location_id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete PostgreSQL location record: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check deleted location records: %w", err)
	}
	if count == 0 && !s.timescale {
		return ErrNotFound
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanLocation(row rowScanner) (models.Location, error) {
	var location models.Location
	var updatedAt sql.NullTime
	err := row.Scan(
		&location.ID, &location.UID, &location.EmployeeID, &location.Name, &location.Email,
		&location.Phone, &location.Role, &location.Lat, &location.Log, &location.AccuracyMeters,
		&location.BatteryStatus, &location.IsOnShift, &location.ShiftStartedAt,
		&location.GeneratedAt, &location.CreatedAt, &updatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return models.Location{}, ErrNotFound
		}
		return models.Location{}, fmt.Errorf("scan PostgreSQL location record: %w", err)
	}
	if updatedAt.Valid {
		location.UpdatedAt = updatedAt.Time
	}
	return location, nil
}

func mapPostgresError(operation string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrConflict
	}
	return fmt.Errorf("%s: %w", operation, err)
}
