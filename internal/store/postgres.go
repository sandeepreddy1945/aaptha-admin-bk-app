package store

import (
	"context"
	"database/sql"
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

func (s *Postgres) SaveLocation(ctx context.Context, location models.Location) error {
	return insertLocationRows(ctx, s.DB, []models.Location{location})
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanLocation(row rowScanner) (models.Location, error) {
	var location models.Location
	err := row.Scan(
		&location.ID, &location.UID, &location.EmployeeID, &location.Name,
		&location.Lat, &location.Log, &location.AccuracyMeters, &location.BatteryStatus, &location.IsOnShift,
		&location.GeneratedAt, &location.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return models.Location{}, ErrNotFound
		}
		return models.Location{}, fmt.Errorf("scan PostgreSQL location record: %w", err)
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
