package models

import "time"

type EmergencyContact struct {
	Name         string `json:"name,omitempty"`
	Relationship string `json:"relationship,omitempty"`
	PhoneNumber  string `json:"phoneNumber,omitempty"`
}

type Client struct {
	ID                  int64            `json:"id"`
	PublicID            string           `json:"publicId,omitempty"`
	FullName            string           `json:"fullName"`
	DisplayName         string           `json:"displayName,omitempty"`
	Age                 int              `json:"age"`
	MedicalConditions   []string         `json:"medicalConditions,omitempty"`
	Allergies           []string         `json:"allergies,omitempty"`
	Medications         []string         `json:"medications,omitempty"`
	BloodGroup          string           `json:"bloodGroup,omitempty"`
	MedicalNotes        string           `json:"medicalNotes,omitempty"`
	Address             string           `json:"address,omitempty"`
	LocationDescription string           `json:"locationDescription,omitempty"`
	Latitude            *float64         `json:"latitude,omitempty"`
	Longitude           *float64         `json:"longitude,omitempty"`
	AltitudeMeters      *float64         `json:"altitudeMeters,omitempty"`
	MapLink             string           `json:"mapLink,omitempty"`
	PhoneNumber         string           `json:"phoneNumber,omitempty"`
	EmergencyContact1   EmergencyContact `json:"emergencyContact1"`
	EmergencyContact2   EmergencyContact `json:"emergencyContact2"`
	PreferredLanguage   string           `json:"preferredLanguage,omitempty"`
	MobilityNotes       string           `json:"mobilityNotes,omitempty"`
	AdditionalNotes     string           `json:"additionalNotes,omitempty"`
	CreatedAt           time.Time        `json:"createdAt,omitempty"`
	UpdatedAt           time.Time        `json:"updatedAt,omitempty"`
}
