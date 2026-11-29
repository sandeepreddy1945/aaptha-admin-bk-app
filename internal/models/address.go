package models

import "time"

type Address struct {
	ID          string    `json:"id"`
	ClientID    *int64    `json:"clientId,omitempty"`
	UserID      *int64    `json:"userId,omitempty"`
	Type        string    `json:"type"`
	DoorNumber  string    `json:"doorNumber,omitempty"`
	HouseNumber string    `json:"houseNumber,omitempty"`
	StreetName  string    `json:"streetName,omitempty"`
	AddressLine string    `json:"addressLine,omitempty"`
	Landmark    string    `json:"landmark,omitempty"`
	City        string    `json:"city,omitempty"`
	District    string    `json:"district,omitempty"`
	State       string    `json:"state,omitempty"`
	Country     string    `json:"country,omitempty"`
	PostalCode  string    `json:"postalCode"`
	Latitude    *float64  `json:"latitude,omitempty"`
	Longitude   *float64  `json:"longitude,omitempty"`
	CreatedAt   time.Time `json:"createdAt,omitempty"`
	UpdatedAt   time.Time `json:"updatedAt,omitempty"`
}
