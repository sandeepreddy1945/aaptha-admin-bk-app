package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/aaptha-admin-bk-app/internal/models"
)

const clientColumns = `client_id, public_id, full_name, display_name, age, medical_conditions, allergies, medications,
	blood_group, medical_notes, address, location_description, latitude, longitude, altitude_meters,
	map_link, phone_number, emergency_contact_1, emergency_contact_2, preferred_language,
	mobility_notes, additional_notes, created_at, updated_at`

type clientRowScanner interface {
	Scan(...any) error
}

func (s *Postgres) ListClients(ctx context.Context) ([]models.Client, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+clientColumns+` FROM clients ORDER BY full_name, client_id`)
	if err != nil {
		return nil, fmt.Errorf("list PostgreSQL clients: %w", err)
	}
	defer rows.Close()
	clients := make([]models.Client, 0)
	for rows.Next() {
		client, err := scanClient(rows)
		if err != nil {
			return nil, err
		}
		clients = append(clients, client)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate PostgreSQL clients: %w", err)
	}
	return clients, nil
}

func (s *Postgres) GetClient(ctx context.Context, id int64) (models.Client, error) {
	client, err := scanClient(s.DB.QueryRowContext(ctx, `SELECT `+clientColumns+` FROM clients WHERE client_id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return models.Client{}, ErrNotFound
	}
	return client, err
}

func (s *Postgres) CreateClient(ctx context.Context, client models.Client) (models.Client, error) {
	conditions, err := json.Marshal(client.MedicalConditions)
	if err != nil {
		return models.Client{}, fmt.Errorf("encode client medical conditions: %w", err)
	}
	allergies, err := json.Marshal(client.Allergies)
	if err != nil {
		return models.Client{}, fmt.Errorf("encode client allergies: %w", err)
	}
	medications, err := json.Marshal(client.Medications)
	if err != nil {
		return models.Client{}, fmt.Errorf("encode client medications: %w", err)
	}
	contact1, err := json.Marshal(client.EmergencyContact1)
	if err != nil {
		return models.Client{}, fmt.Errorf("encode first client emergency contact: %w", err)
	}
	contact2, err := json.Marshal(client.EmergencyContact2)
	if err != nil {
		return models.Client{}, fmt.Errorf("encode second client emergency contact: %w", err)
	}
	err = s.DB.QueryRowContext(ctx, `INSERT INTO clients (
		full_name, display_name, age, medical_conditions, allergies, medications,
		blood_group, medical_notes, address, location_description, latitude, longitude, altitude_meters,
		map_link, phone_number, emergency_contact_1, emergency_contact_2, preferred_language,
		mobility_notes, additional_notes, created_at, updated_at, public_id
	) VALUES (
		$1, $2, $3, $4::jsonb, $5::jsonb, $6::jsonb, $7, $8, $9, $10, $11, $12, $13,
		$14, $15, $16::jsonb, $17::jsonb, $18, $19, $20, $21, $22, NULLIF($23, '')
	) RETURNING client_id, public_id`, client.FullName, client.DisplayName, client.Age, string(conditions), string(allergies),
		string(medications), client.BloodGroup, client.MedicalNotes, client.Address, client.LocationDescription,
		nullableFloat(client.Latitude), nullableFloat(client.Longitude), nullableFloat(client.AltitudeMeters),
		client.MapLink, client.PhoneNumber, string(contact1), string(contact2), client.PreferredLanguage,
		client.MobilityNotes, client.AdditionalNotes, client.CreatedAt, client.UpdatedAt, client.PublicID).
		Scan(&client.ID, &client.PublicID)
	if err != nil {
		return models.Client{}, mapPostgresError("create PostgreSQL client", err)
	}
	return client, nil
}

func (s *Postgres) UpdateClient(ctx context.Context, client models.Client) error {
	conditions, err := json.Marshal(client.MedicalConditions)
	if err != nil {
		return fmt.Errorf("encode client medical conditions: %w", err)
	}
	allergies, err := json.Marshal(client.Allergies)
	if err != nil {
		return fmt.Errorf("encode client allergies: %w", err)
	}
	medications, err := json.Marshal(client.Medications)
	if err != nil {
		return fmt.Errorf("encode client medications: %w", err)
	}
	contact1, err := json.Marshal(client.EmergencyContact1)
	if err != nil {
		return fmt.Errorf("encode first client emergency contact: %w", err)
	}
	contact2, err := json.Marshal(client.EmergencyContact2)
	if err != nil {
		return fmt.Errorf("encode second client emergency contact: %w", err)
	}
	result, err := s.DB.ExecContext(ctx, `UPDATE clients SET
		full_name = $2, display_name = $3, age = $4, medical_conditions = $5::jsonb,
		allergies = $6::jsonb, medications = $7::jsonb, blood_group = $8, medical_notes = $9,
		address = $10, location_description = $11, latitude = $12, longitude = $13, altitude_meters = $14,
		map_link = $15, phone_number = $16, emergency_contact_1 = $17::jsonb, emergency_contact_2 = $18::jsonb,
		preferred_language = $19, mobility_notes = $20, additional_notes = $21, updated_at = $22,
		record_updated_at = now()
		WHERE client_id = $1`, client.ID, client.FullName, client.DisplayName, client.Age, string(conditions),
		string(allergies), string(medications), client.BloodGroup, client.MedicalNotes, client.Address,
		client.LocationDescription, nullableFloat(client.Latitude), nullableFloat(client.Longitude),
		nullableFloat(client.AltitudeMeters), client.MapLink, client.PhoneNumber, string(contact1), string(contact2),
		client.PreferredLanguage, client.MobilityNotes, client.AdditionalNotes, client.UpdatedAt)
	if err != nil {
		return mapPostgresError("update PostgreSQL client", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check updated PostgreSQL client: %w", err)
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
}

func scanClient(row clientRowScanner) (models.Client, error) {
	var client models.Client
	var conditions, allergies, medications, contact1, contact2 []byte
	var latitude, longitude, altitude sql.NullFloat64
	err := row.Scan(
		&client.ID, &client.PublicID, &client.FullName, &client.DisplayName, &client.Age,
		&conditions, &allergies, &medications, &client.BloodGroup, &client.MedicalNotes,
		&client.Address, &client.LocationDescription, &latitude, &longitude, &altitude,
		&client.MapLink, &client.PhoneNumber, &contact1, &contact2, &client.PreferredLanguage,
		&client.MobilityNotes, &client.AdditionalNotes, &client.CreatedAt, &client.UpdatedAt,
	)
	if err != nil {
		return models.Client{}, err
	}
	if err := json.Unmarshal(conditions, &client.MedicalConditions); err != nil {
		return models.Client{}, fmt.Errorf("decode client medical conditions: %w", err)
	}
	if err := json.Unmarshal(allergies, &client.Allergies); err != nil {
		return models.Client{}, fmt.Errorf("decode client allergies: %w", err)
	}
	if err := json.Unmarshal(medications, &client.Medications); err != nil {
		return models.Client{}, fmt.Errorf("decode client medications: %w", err)
	}
	if err := json.Unmarshal(contact1, &client.EmergencyContact1); err != nil {
		return models.Client{}, fmt.Errorf("decode first client emergency contact: %w", err)
	}
	if err := json.Unmarshal(contact2, &client.EmergencyContact2); err != nil {
		return models.Client{}, fmt.Errorf("decode second client emergency contact: %w", err)
	}
	if latitude.Valid {
		client.Latitude = &latitude.Float64
	}
	if longitude.Valid {
		client.Longitude = &longitude.Float64
	}
	if altitude.Valid {
		client.AltitudeMeters = &altitude.Float64
	}
	return client, nil
}

func nullableFloat(value *float64) any {
	if value == nil {
		return nil
	}
	return *value
}
