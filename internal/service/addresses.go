package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aaptha-admin-bk-app/internal/models"
)

type AddressRepository interface {
	ListClientAddresses(context.Context, int64) ([]models.Address, error)
	ListUserAddresses(context.Context, int64) ([]models.Address, error)
	GetAddress(context.Context, string) (models.Address, error)
	CreateAddress(context.Context, models.Address) error
	UpdateAddress(context.Context, models.Address) error
	DeleteAddress(context.Context, string) error
}

type Addresses struct {
	repository AddressRepository
}

func NewAddresses(repository AddressRepository) *Addresses {
	return &Addresses{repository: repository}
}

func (s *Addresses) ListForClient(ctx context.Context, rawClientID string) ([]models.Address, error) {
	clientID, err := parseAddressOwnerID(rawClientID, "clientId")
	if err != nil {
		return nil, err
	}
	return s.repository.ListClientAddresses(ctx, clientID)
}

func (s *Addresses) ListForUser(ctx context.Context, rawUserID string) ([]models.Address, error) {
	userID, err := parseAddressOwnerID(rawUserID, "userId")
	if err != nil {
		return nil, err
	}
	return s.repository.ListUserAddresses(ctx, userID)
}

func (s *Addresses) CreateForClient(ctx context.Context, rawClientID string, address models.Address) (models.Address, error) {
	clientID, err := parseAddressOwnerID(rawClientID, "clientId")
	if err != nil {
		return models.Address{}, err
	}
	if address.ID != "" || address.ClientID != nil || address.UserID != nil {
		return models.Address{}, invalid("address id and owner are assigned by the server")
	}
	address.ClientID = int64Pointer(clientID)
	return s.create(ctx, address)
}

func (s *Addresses) CreateForUser(ctx context.Context, rawUserID string, address models.Address) (models.Address, error) {
	userID, err := parseAddressOwnerID(rawUserID, "userId")
	if err != nil {
		return models.Address{}, err
	}
	if address.ID != "" || address.ClientID != nil || address.UserID != nil {
		return models.Address{}, invalid("address id and owner are assigned by the server")
	}
	address.UserID = int64Pointer(userID)
	return s.create(ctx, address)
}

func (s *Addresses) create(ctx context.Context, address models.Address) (models.Address, error) {
	if err := validateAddress(&address); err != nil {
		return models.Address{}, err
	}
	id, err := generateAddressID()
	if err != nil {
		return models.Address{}, err
	}
	address.ID = id
	address.CreatedAt = time.Now().UTC()
	address.UpdatedAt = address.CreatedAt
	if err := s.repository.CreateAddress(ctx, address); err != nil {
		return models.Address{}, err
	}
	return address, nil
}

func (s *Addresses) Get(ctx context.Context, id string) (models.Address, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return models.Address{}, invalid("addressId is required")
	}
	return s.repository.GetAddress(ctx, id)
}

func (s *Addresses) Replace(ctx context.Context, id string, address models.Address) (models.Address, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return models.Address{}, invalid("addressId is required")
	}
	current, err := s.repository.GetAddress(ctx, id)
	if err != nil {
		return models.Address{}, err
	}
	if address.ID != "" && address.ID != current.ID {
		return models.Address{}, invalid("address id cannot be changed")
	}
	if (address.ClientID != nil && !sameOwnerID(address.ClientID, current.ClientID)) ||
		(address.UserID != nil && !sameOwnerID(address.UserID, current.UserID)) {
		return models.Address{}, invalid("address owner cannot be changed")
	}
	address.ID = current.ID
	address.ClientID = current.ClientID
	address.UserID = current.UserID
	address.CreatedAt = current.CreatedAt
	address.UpdatedAt = time.Now().UTC()
	if err := validateAddress(&address); err != nil {
		return models.Address{}, err
	}
	if err := s.repository.UpdateAddress(ctx, address); err != nil {
		return models.Address{}, err
	}
	return address, nil
}

func (s *Addresses) Patch(ctx context.Context, id string, changes map[string]json.RawMessage) (models.Address, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return models.Address{}, invalid("addressId is required")
	}
	if len(changes) == 0 {
		return models.Address{}, invalid("PATCH body must contain at least one field")
	}
	current, err := s.repository.GetAddress(ctx, id)
	if err != nil {
		return models.Address{}, err
	}
	allowedFields := map[string]struct{}{
		"type": {}, "doorNumber": {}, "houseNumber": {}, "streetName": {}, "addressLine": {},
		"landmark": {}, "city": {}, "district": {}, "state": {}, "country": {},
		"postalCode": {}, "latitude": {}, "longitude": {},
	}
	merged, err := json.Marshal(current)
	if err != nil {
		return models.Address{}, fmt.Errorf("encode current address for PATCH: %w", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(merged, &fields); err != nil {
		return models.Address{}, fmt.Errorf("decode current address for PATCH: %w", err)
	}
	for key, value := range changes {
		if _, ok := allowedFields[key]; !ok {
			return models.Address{}, invalid(fmt.Sprintf("unsupported address field %q", key))
		}
		if len(value) == 0 {
			return models.Address{}, invalid(fmt.Sprintf("address field %q has no value", key))
		}
		fields[key] = value
	}
	merged, err = json.Marshal(fields)
	if err != nil {
		return models.Address{}, fmt.Errorf("encode address PATCH fields: %w", err)
	}
	var address models.Address
	if err := json.Unmarshal(merged, &address); err != nil {
		return models.Address{}, invalid(fmt.Sprintf("invalid address PATCH value: %v", err))
	}
	address.ID = current.ID
	address.ClientID = current.ClientID
	address.UserID = current.UserID
	address.CreatedAt = current.CreatedAt
	address.UpdatedAt = time.Now().UTC()
	if err := validateAddress(&address); err != nil {
		return models.Address{}, err
	}
	if err := s.repository.UpdateAddress(ctx, address); err != nil {
		return models.Address{}, err
	}
	return address, nil
}

func (s *Addresses) Delete(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return invalid("addressId is required")
	}
	return s.repository.DeleteAddress(ctx, id)
}

func validateAddress(address *models.Address) error {
	if (address.ClientID == nil) == (address.UserID == nil) {
		return invalid("exactly one of clientId or userId is required")
	}
	if (address.ClientID != nil && *address.ClientID < 0) || (address.UserID != nil && *address.UserID < 0) {
		return invalid("owner id must be a non-negative integer")
	}
	address.Type = strings.ToLower(strings.TrimSpace(address.Type))
	if address.Type != "permanent" && address.Type != "temporary" {
		return invalid("type must be permanent or temporary")
	}
	address.DoorNumber = strings.TrimSpace(address.DoorNumber)
	address.HouseNumber = strings.TrimSpace(address.HouseNumber)
	address.StreetName = strings.TrimSpace(address.StreetName)
	address.AddressLine = strings.TrimSpace(address.AddressLine)
	address.Landmark = strings.TrimSpace(address.Landmark)
	address.City = strings.TrimSpace(address.City)
	address.District = strings.TrimSpace(address.District)
	address.State = strings.TrimSpace(address.State)
	address.Country = strings.TrimSpace(address.Country)
	address.PostalCode = strings.TrimSpace(address.PostalCode)
	if address.PostalCode == "" {
		return invalid("postalCode is required")
	}
	if (address.Latitude == nil) != (address.Longitude == nil) {
		return invalid("latitude and longitude must be provided together")
	}
	if address.Latitude != nil && (*address.Latitude < -90 || *address.Latitude > 90) {
		return invalid("latitude must be between -90 and 90")
	}
	if address.Longitude != nil && (*address.Longitude < -180 || *address.Longitude > 180) {
		return invalid("longitude must be between -180 and 180")
	}
	for _, field := range []struct {
		name  string
		value string
		max   int
	}{
		{"doorNumber", address.DoorNumber, 32}, {"houseNumber", address.HouseNumber, 64},
		{"streetName", address.StreetName, 200}, {"addressLine", address.AddressLine, 500},
		{"landmark", address.Landmark, 200}, {"city", address.City, 120},
		{"district", address.District, 120}, {"state", address.State, 120},
		{"country", address.Country, 120}, {"postalCode", address.PostalCode, 32},
	} {
		if utf8.RuneCountInString(field.value) > field.max {
			return invalid(field.name + " exceeds its maximum length")
		}
	}
	return nil
}

func parseAddressOwnerID(value, field string) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil || id < 0 {
		return 0, invalid(field + " must be a non-negative integer")
	}
	return id, nil
}

func int64Pointer(value int64) *int64 {
	return &value
}

func sameOwnerID(left, right *int64) bool {
	return left != nil && right != nil && *left == *right
}

func generateAddressID() (string, error) {
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return "", fmt.Errorf("generate address ID: %w", err)
	}
	return hex.EncodeToString(id), nil
}
