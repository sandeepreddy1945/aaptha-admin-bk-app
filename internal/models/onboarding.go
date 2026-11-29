package models

import "time"

type OnboardingDocumentType struct {
	Type             string   `json:"type"`
	DisplayName      string   `json:"displayName"`
	Required         bool     `json:"required"`
	Enabled          bool     `json:"enabled"`
	AllowedMIMETypes []string `json:"allowedMimeTypes"`
}

type EmployeeOnboarding struct {
	ID             int64                        `json:"id"`
	UserID         int64                        `json:"userId"`
	PublicID       string                       `json:"publicId,omitempty"`
	Email          string                       `json:"email,omitempty"`
	FirstName      string                       `json:"firstName,omitempty"`
	LastName       string                       `json:"lastName,omitempty"`
	Status         string                       `json:"status"`
	ReviewerUserID *int64                       `json:"reviewerUserId,omitempty"`
	ReviewerNotes  string                       `json:"reviewerNotes,omitempty"`
	SubmittedAt    *time.Time                   `json:"submittedAt,omitempty"`
	ReviewedAt     *time.Time                   `json:"reviewedAt,omitempty"`
	CreatedAt      time.Time                    `json:"createdAt"`
	UpdatedAt      time.Time                    `json:"updatedAt"`
	Documents      []EmployeeOnboardingDocument `json:"documents,omitempty"`
}

type EmployeeOnboardingDocument struct {
	ID               int64      `json:"id"`
	OnboardingID     int64      `json:"onboardingId"`
	DocumentType     string     `json:"documentType"`
	OriginalFilename string     `json:"originalFilename"`
	ContentType      string     `json:"contentType"`
	SizeBytes        int64      `json:"sizeBytes"`
	Status           string     `json:"status"`
	ReviewerNotes    string     `json:"reviewerNotes,omitempty"`
	ReviewedByUserID *int64     `json:"reviewedByUserId,omitempty"`
	UploadedAt       time.Time  `json:"uploadedAt"`
	ReviewedAt       *time.Time `json:"reviewedAt,omitempty"`
	ObjectKey        string     `json:"-"`
}

type OnboardingReview struct {
	Status        string `json:"status"`
	ReviewerNotes string `json:"reviewerNotes,omitempty"`
}

type OnboardingDocumentReview struct {
	Status        string `json:"status"`
	ReviewerNotes string `json:"reviewerNotes,omitempty"`
}
