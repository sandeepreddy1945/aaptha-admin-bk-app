package models

import "time"

type WorkflowItem struct {
	ID               int64               `json:"id"`
	TaskKey          string              `json:"taskKey"`
	ParentItemID     *int64              `json:"parentItemId,omitempty"`
	Kind             string              `json:"kind"`
	Title            string              `json:"title"`
	Description      string              `json:"description,omitempty"`
	Status           string              `json:"status"`
	Priority         string              `json:"priority"`
	AssignedToUserID *int64              `json:"assignedToUserId,omitempty"`
	CreatedByUserID  int64               `json:"createdByUserId,omitempty"`
	SourceType       string              `json:"sourceType,omitempty"`
	SourceID         *int64              `json:"sourceId,omitempty"`
	DueAt            *time.Time          `json:"dueAt,omitempty"`
	ScheduledAt      *time.Time          `json:"scheduledAt,omitempty"`
	CreatedAt        time.Time           `json:"createdAt"`
	UpdatedAt        time.Time           `json:"updatedAt"`
	CompletedAt      *time.Time          `json:"completedAt,omitempty"`
	Actions          []WorkflowItem      `json:"actions,omitempty"`
	Events           []WorkflowItemEvent `json:"events,omitempty"`
}
type WorkflowItemEvent struct {
	ID             int64          `json:"id"`
	WorkflowItemID int64          `json:"workflowItemId"`
	ActorUserID    *int64         `json:"actorUserId,omitempty"`
	EventType      string         `json:"eventType"`
	Details        map[string]any `json:"details,omitempty"`
	OccurredAt     time.Time      `json:"occurredAt"`
}
type CreateWorkflowItemInput struct {
	Kind             string     `json:"kind"`
	Title            string     `json:"title"`
	Description      string     `json:"description,omitempty"`
	Priority         string     `json:"priority,omitempty"`
	AssignedToUserID *int64     `json:"assignedToUserId,omitempty"`
	SourceType       string     `json:"sourceType,omitempty"`
	SourceID         *int64     `json:"sourceId,omitempty"`
	DueAt            *time.Time `json:"dueAt,omitempty"`
	ScheduledAt      *time.Time `json:"scheduledAt,omitempty"`
}
type UpdateWorkflowItemInput struct {
	Status           *string    `json:"status,omitempty"`
	Priority         *string    `json:"priority,omitempty"`
	AssignedToUserID *int64     `json:"assignedToUserId,omitempty"`
	DueAt            *time.Time `json:"dueAt,omitempty"`
	ScheduledAt      *time.Time `json:"scheduledAt,omitempty"`
}
