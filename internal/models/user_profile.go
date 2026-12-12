package models

import "time"

// UserProfileRecord mirrors the user_profile table, populated from Casdoor.
type UserProfileRecord struct {
	ID            int64      `json:"id"`
	EmpID         string     `json:"empId"`
	CasdoorID     string     `json:"casdoorId"`
	UserName      string     `json:"userName"`
	Org           string     `json:"org"`
	FullName      string     `json:"fullName"`
	Email         string     `json:"email"`
	PhoneNumber   string     `json:"phoneNumber"`
	IsAdmin       bool       `json:"isAdmin"`
	IsDeactivated bool       `json:"isDeactivated"`
	DeactiveTS    *time.Time `json:"deactiveTs,omitempty"`
	CreateTS      time.Time  `json:"createTs"`
	UpdatedTS     time.Time  `json:"updatedTs"`
}

// EmployeeDirectoryEntry is the minimal employee record used to map employee ids and uids to names.
type EmployeeDirectoryEntry struct {
	Name       string `json:"name"`
	UID        string `json:"uid"`
	EmployeeID string `json:"employeeId"`
}

// UserProfilePage is one page of user_profile records.
type UserProfilePage struct {
	Users    []UserProfileRecord `json:"users"`
	Page     int                 `json:"page"`
	PageSize int                 `json:"pageSize"`
	Total    int64               `json:"total"`
}
