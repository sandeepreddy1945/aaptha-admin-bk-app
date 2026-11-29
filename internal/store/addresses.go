package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/aaptha-admin-bk-app/internal/models"
)

const addressColumns = `address_id, client_id, user_id, address_type, door_number, house_number,
	street_name, address_line, landmark, city, district, state, country, postal_code, latitude, longitude,
	created_at, updated_at`

type addressRowScanner interface {
	Scan(...any) error
}

func (s *Postgres) ListClientAddresses(ctx context.Context, clientID int64) ([]models.Address, error) {
	return s.listOwnerAddresses(ctx, "client_id", "clients", clientID)
}

func (s *Postgres) ListUserAddresses(ctx context.Context, userID int64) ([]models.Address, error) {
	return s.listOwnerAddresses(ctx, "user_id", "user_profiles", userID)
}

func (s *Postgres) listOwnerAddresses(ctx context.Context, ownerColumn, ownerTable string, ownerID int64) ([]models.Address, error) {
	var ownerField string
	switch ownerColumn {
	case "client_id":
		ownerTable = "clients"
		ownerField = "client_id"
	case "user_id":
		ownerTable = "user_profiles"
		ownerField = "user_id"
	default:
		return nil, fmt.Errorf("unsupported address owner column %q", ownerColumn)
	}
	var exists bool
	if err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM `+ownerTable+` WHERE `+ownerField+` = $1)`, ownerID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("check address owner: %w", err)
	}
	if !exists {
		return nil, ErrNotFound
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+addressColumns+` FROM addresses WHERE `+ownerColumn+` = $1 ORDER BY address_type, created_at, address_id`, ownerID)
	if err != nil {
		return nil, fmt.Errorf("list PostgreSQL addresses: %w", err)
	}
	defer rows.Close()
	addresses := make([]models.Address, 0)
	for rows.Next() {
		address, err := scanAddress(rows)
		if err != nil {
			return nil, err
		}
		addresses = append(addresses, address)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate PostgreSQL addresses: %w", err)
	}
	return addresses, nil
}

func (s *Postgres) GetAddress(ctx context.Context, id string) (models.Address, error) {
	address, err := scanAddress(s.DB.QueryRowContext(ctx, `SELECT `+addressColumns+` FROM addresses WHERE address_id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return models.Address{}, ErrNotFound
	}
	return address, err
}

func (s *Postgres) CreateAddress(ctx context.Context, address models.Address) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO addresses (
		address_id, client_id, user_id, address_type, door_number, house_number, street_name,
		address_line, landmark, city, district, state, country, postal_code, latitude, longitude,
		created_at, updated_at
	) VALUES (
		$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18
	)`, address.ID, nullableInt64(address.ClientID), nullableInt64(address.UserID), address.Type, address.DoorNumber, address.HouseNumber,
		address.StreetName, address.AddressLine, address.Landmark, address.City, address.District,
		address.State, address.Country, address.PostalCode, nullableFloat(address.Latitude),
		nullableFloat(address.Longitude), address.CreatedAt, address.UpdatedAt)
	if err != nil {
		return mapAddressWriteError("create PostgreSQL address", err)
	}
	return nil
}

func (s *Postgres) UpdateAddress(ctx context.Context, address models.Address) error {
	result, err := s.DB.ExecContext(ctx, `UPDATE addresses SET
		address_type = $2, door_number = $3, house_number = $4, street_name = $5, address_line = $6,
		landmark = $7, city = $8, district = $9, state = $10, country = $11, postal_code = $12,
		latitude = $13, longitude = $14, updated_at = $15, record_updated_at = now()
		WHERE address_id = $1`, address.ID, address.Type, address.DoorNumber, address.HouseNumber,
		address.StreetName, address.AddressLine, address.Landmark, address.City, address.District,
		address.State, address.Country, address.PostalCode, nullableFloat(address.Latitude),
		nullableFloat(address.Longitude), address.UpdatedAt)
	if err != nil {
		return mapAddressWriteError("update PostgreSQL address", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check updated PostgreSQL address: %w", err)
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Postgres) DeleteAddress(ctx context.Context, id string) error {
	result, err := s.DB.ExecContext(ctx, `DELETE FROM addresses WHERE address_id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete PostgreSQL address: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check deleted PostgreSQL address: %w", err)
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
}

func scanAddress(row addressRowScanner) (models.Address, error) {
	var address models.Address
	var clientID, userID sql.NullInt64
	var latitude, longitude sql.NullFloat64
	err := row.Scan(
		&address.ID, &clientID, &userID, &address.Type, &address.DoorNumber, &address.HouseNumber,
		&address.StreetName, &address.AddressLine, &address.Landmark, &address.City, &address.District,
		&address.State, &address.Country, &address.PostalCode, &latitude, &longitude,
		&address.CreatedAt, &address.UpdatedAt,
	)
	if err != nil {
		return models.Address{}, err
	}
	if clientID.Valid {
		address.ClientID = &clientID.Int64
	}
	if userID.Valid {
		address.UserID = &userID.Int64
	}
	if latitude.Valid {
		address.Latitude = &latitude.Float64
	}
	if longitude.Valid {
		address.Longitude = &longitude.Float64
	}
	return address, nil
}

func nullableInt64(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}

func mapAddressWriteError(operation string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return ErrNotFound
	}
	return mapPostgresError(operation, err)
}
