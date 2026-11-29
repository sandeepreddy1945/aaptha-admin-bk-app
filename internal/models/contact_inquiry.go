package models

import "time"

type ContactInquiry struct {
	ID                  int64                   `json:"id"`
	CustomerName        string                  `json:"customerName"`
	Email               string                  `json:"email"`
	Phone               string                  `json:"phone"`
	Query               string                  `json:"query"`
	PreferredChannel    string                  `json:"preferredChannel"`
	Status              string                  `json:"status"`
	ClosedReason        string                  `json:"closedReason,omitempty"`
	AssignedToUserID    *int64                  `json:"assignedToUserId,omitempty"`
	UnansweredAttempts  int                     `json:"unansweredAttempts"`
	ContactAttemptCount int                     `json:"contactAttemptCount"`
	CreatedAt           time.Time               `json:"createdAt"`
	UpdatedAt           time.Time               `json:"updatedAt"`
	Actions             []ContactInquiryAction  `json:"actions,omitempty"`
	Attempts            []ContactInquiryAttempt `json:"attempts,omitempty"`
	Events              []ContactInquiryEvent   `json:"events,omitempty"`
}

type ContactInquiryAction struct {
	ID               int64      `json:"id"`
	InquiryID        int64      `json:"inquiryId"`
	CreatedByUserID  int64      `json:"createdByUserId,omitempty"`
	AssignedToUserID *int64     `json:"assignedToUserId,omitempty"`
	Type             string     `json:"type"`
	Description      string     `json:"description"`
	Status           string     `json:"status"`
	DueAt            *time.Time `json:"dueAt,omitempty"`
	ScheduledAt      *time.Time `json:"scheduledAt,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
	CompletedAt      *time.Time `json:"completedAt,omitempty"`
}

type ContactInquiryAttempt struct {
	ID            int64     `json:"id"`
	InquiryID     int64     `json:"inquiryId"`
	ActorUserID   int64     `json:"actorUserId,omitempty"`
	Channel       string    `json:"channel"`
	Result        string    `json:"result"`
	Notes         string    `json:"notes,omitempty"`
	AttemptNumber int       `json:"attemptNumber"`
	OccurredAt    time.Time `json:"occurredAt"`
}

type ContactInquiryEvent struct {
	ID          int64          `json:"id"`
	InquiryID   int64          `json:"inquiryId"`
	ActorUserID *int64         `json:"actorUserId,omitempty"`
	EventType   string         `json:"eventType"`
	Details     map[string]any `json:"details,omitempty"`
	OccurredAt  time.Time      `json:"occurredAt"`
}

type ContactInquiryStatusUpdate struct {
	Status       string `json:"status"`
	ClosedReason string `json:"closedReason,omitempty"`
}

type ContactAttemptInput struct {
	Channel string `json:"channel"`
	Result  string `json:"result"`
	Notes   string `json:"notes,omitempty"`
}

type ContactInquiryActionInput struct {
	Type             string     `json:"type"`
	Description      string     `json:"description"`
	AssignedToUserID *int64     `json:"assignedToUserId,omitempty"`
	DueAt            *time.Time `json:"dueAt,omitempty"`
	ScheduledAt      *time.Time `json:"scheduledAt,omitempty"`
}
