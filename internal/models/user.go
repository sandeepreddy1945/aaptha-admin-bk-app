package models

import "time"

type UserProfile struct {
	ID                    int64     `json:"id" firestore:"-"`
	PublicID              string    `json:"publicId,omitempty" firestore:"-"`
	EmailID               string    `json:"emailId" firestore:"emailId"`
	UID                   string    `json:"uid,omitempty" firestore:"uid,omitempty"`
	Email                 string    `json:"email,omitempty" firestore:"email,omitempty"`
	FirstName             string    `json:"firstName" firestore:"firstName"`
	MiddleName            string    `json:"middleName" firestore:"middleName"`
	LastName              string    `json:"lastName" firestore:"lastName"`
	AlternateEmail        string    `json:"alternateEmail" firestore:"alternateEmail"`
	PrimaryPhone          string    `json:"primaryPhone" firestore:"primaryPhone"`
	SecondaryPhone        string    `json:"secondaryPhone" firestore:"secondaryPhone"`
	PhoneNumber           string    `json:"phoneNumber,omitempty" firestore:"phoneNumber,omitempty"`
	Address               string    `json:"address" firestore:"address"`
	EmployeeID            string    `json:"employeeId" firestore:"employeeId"`
	AadhaarNumber         string    `json:"aadhaarNumber,omitempty" firestore:"aadhaarNumber,omitempty"`
	Role                  string    `json:"role" firestore:"role"`
	Roles                 []string  `json:"roles,omitempty" firestore:"-"`
	AccountStatus         string    `json:"accountStatus" firestore:"accountStatus"`
	EmploymentStatus      string    `json:"employmentStatus,omitempty" firestore:"employmentStatus,omitempty"`
	DeactivatedAt         time.Time `json:"deactivatedAt,omitempty" firestore:"deactivatedAt,omitempty"`
	ActivatedAt           time.Time `json:"activatedAt,omitempty" firestore:"activatedAt,omitempty"`
	PreviousAccountStatus string    `json:"-" firestore:"previousAccountStatus,omitempty"`
	DisplayName           string    `json:"displayName,omitempty" firestore:"displayName,omitempty"`
	PhotoURL              string    `json:"photoURL,omitempty" firestore:"photoURL,omitempty"`
	Providers             []string  `json:"providers,omitempty" firestore:"providers,omitempty"`
	CreatedAt             time.Time `json:"createdAt,omitempty" firestore:"createdAt,omitempty"`
	UpdatedAt             time.Time `json:"updatedAt,omitempty" firestore:"updatedAt,omitempty"`
	LegacyProfile         bool      `json:"-" firestore:"-"`
}
