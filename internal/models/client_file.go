package models

import "time"

type ClientFile struct {
	ID          string    `json:"id"`
	ClientID    string    `json:"clientId"`
	Filename    string    `json:"filename"`
	ContentType string    `json:"contentType"`
	Size        int64     `json:"size"`
	UploadedAt  time.Time `json:"uploadedAt"`
}
