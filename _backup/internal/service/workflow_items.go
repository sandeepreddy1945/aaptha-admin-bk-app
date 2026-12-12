package service

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/aaptha-admin-bk-app/internal/models"
)

type WorkflowItemRepository interface {
	CreateWorkflowItem(context.Context, models.WorkflowItem, int64) (models.WorkflowItem, error)
	GetWorkflowItem(context.Context, int64) (models.WorkflowItem, error)
	ListWorkflowItems(context.Context, string, *int64, string) ([]models.WorkflowItem, error)
	UpdateWorkflowItem(context.Context, int64, int64, models.UpdateWorkflowItemInput) (models.WorkflowItem, error)
	IsActiveWorkflowAssignee(context.Context, int64) (bool, error)
}
type WorkflowItems struct{ repository WorkflowItemRepository }

func NewWorkflowItems(repository WorkflowItemRepository) *WorkflowItems {
	return &WorkflowItems{repository: repository}
}
func (s *WorkflowItems) List(ctx context.Context, status string, assignee *int64, source string) ([]models.WorkflowItem, error) {
	status = strings.TrimSpace(status)
	valid := map[string]bool{"": true, "open": true, "in_progress": true, "waiting": true, "scheduled": true, "completed": true, "cancelled": true, "closed": true}
	if !valid[status] {
		return nil, invalid("workflow status is not supported")
	}
	if assignee != nil && *assignee < 0 {
		return nil, invalid("assignedToUserId must be non-negative")
	}
	source = strings.TrimSpace(source)
	if len(source) > 64 {
		return nil, invalid("sourceType is too long")
	}
	return s.repository.ListWorkflowItems(ctx, status, assignee, source)
}
func (s *WorkflowItems) Get(ctx context.Context, id int64) (models.WorkflowItem, error) {
	if id < 0 {
		return models.WorkflowItem{}, invalid("workflow item id must be non-negative")
	}
	return s.repository.GetWorkflowItem(ctx, id)
}
func (s *WorkflowItems) CreateTask(ctx context.Context, actor int64, p models.CreateWorkflowItemInput) (models.WorkflowItem, error) {
	if actor < 0 {
		return models.WorkflowItem{}, invalid("actor id must be non-negative")
	}
	sourceType := strings.ToLower(strings.TrimSpace(p.SourceType))
	if sourceType == "contact_inquiry" || sourceType == "employee_onboarding" || sourceType == "contact_inquiry_action" || sourceType == "care_visit" || sourceType == "client_incident" {
		return models.WorkflowItem{}, invalid("this source type is managed by its domain workflow")
	}
	p.Kind = "task"
	return s.create(ctx, actor, nil, p)
}
func (s *WorkflowItems) CreateAction(ctx context.Context, parentID, actor int64, p models.CreateWorkflowItemInput) (models.WorkflowItem, error) {
	if parentID < 0 || actor < 0 {
		return models.WorkflowItem{}, invalid("parent and actor ids must be non-negative")
	}
	parent, err := s.repository.GetWorkflowItem(ctx, parentID)
	if err != nil {
		return models.WorkflowItem{}, err
	}
	if parent.Kind != "task" || parent.Status == "completed" || parent.Status == "cancelled" || parent.Status == "closed" {
		return models.WorkflowItem{}, invalid("actions can only be added to an active task")
	}
	p.Kind = "action"
	p.SourceType = parent.SourceType
	p.SourceID = parent.SourceID
	return s.create(ctx, actor, &parentID, p)
}
func (s *WorkflowItems) create(ctx context.Context, actor int64, parent *int64, p models.CreateWorkflowItemInput) (models.WorkflowItem, error) {
	p.Title = strings.TrimSpace(p.Title)
	p.Description = strings.TrimSpace(p.Description)
	p.Priority = strings.TrimSpace(p.Priority)
	p.SourceType = strings.ToLower(strings.TrimSpace(p.SourceType))
	if p.Title == "" || utf8.RuneCountInString(p.Title) > 200 || !textWithin(p.Description, 4000) {
		return models.WorkflowItem{}, invalid("title is required (max 200) and description must be max 4000 characters")
	}
	if p.Priority == "" {
		p.Priority = "normal"
	}
	if p.Priority != "low" && p.Priority != "normal" && p.Priority != "high" && p.Priority != "urgent" {
		return models.WorkflowItem{}, invalid("priority must be low, normal, high, or urgent")
	}
	if len(p.SourceType) > 64 || (p.SourceID != nil && *p.SourceID < 0) {
		return models.WorkflowItem{}, invalid("source metadata is invalid")
	}
	if p.AssignedToUserID != nil {
		ok, err := s.repository.IsActiveWorkflowAssignee(ctx, *p.AssignedToUserID)
		if err != nil {
			return models.WorkflowItem{}, err
		}
		if !ok {
			return models.WorkflowItem{}, invalid("assignee must be an approved active employee")
		}
	}
	item := models.WorkflowItem{ParentItemID: parent, Kind: p.Kind, Title: p.Title, Description: p.Description, Status: "open", Priority: p.Priority, AssignedToUserID: p.AssignedToUserID, SourceType: p.SourceType, SourceID: p.SourceID, DueAt: p.DueAt, ScheduledAt: p.ScheduledAt}
	return s.repository.CreateWorkflowItem(ctx, item, actor)
}
func (s *WorkflowItems) Update(ctx context.Context, id, actor int64, p models.UpdateWorkflowItemInput) (models.WorkflowItem, error) {
	if id < 0 || actor < 0 {
		return models.WorkflowItem{}, invalid("workflow item and actor ids must be non-negative")
	}
	current, err := s.repository.GetWorkflowItem(ctx, id)
	if err != nil {
		return models.WorkflowItem{}, err
	}
	if current.Status == "completed" || current.Status == "cancelled" || current.Status == "closed" {
		return models.WorkflowItem{}, invalid("closed workflow items cannot be changed")
	}
	if current.Kind == "task" {
		switch current.SourceType {
		case "contact_inquiry":
			if p.Status != nil || p.AssignedToUserID != nil {
				return models.WorkflowItem{}, invalid("update contact inquiry status or assignee through its domain workflow")
			}
		case "employee_onboarding":
			if p.Status != nil {
				return models.WorkflowItem{}, invalid("update onboarding status through its domain workflow")
			}
		case "care_visit":
			if p.Status != nil || p.AssignedToUserID != nil || p.DueAt != nil || p.ScheduledAt != nil {
				return models.WorkflowItem{}, invalid("update visit status, assignee, or schedule through the care visit workflow")
			}
		case "client_incident":
			if p.Status != nil {
				return models.WorkflowItem{}, invalid("update incident status through the incident workflow")
			}
		}
	}
	if p.Status != nil {
		next := strings.TrimSpace(*p.Status)
		allowed := map[string]map[string]bool{
			"open":        {"in_progress": true, "waiting": true, "scheduled": true, "completed": true, "cancelled": true, "closed": true},
			"in_progress": {"open": true, "waiting": true, "scheduled": true, "completed": true, "cancelled": true, "closed": true},
			"waiting":     {"in_progress": true, "scheduled": true, "completed": true, "cancelled": true, "closed": true},
			"scheduled":   {"in_progress": true, "waiting": true, "completed": true, "cancelled": true, "closed": true},
		}
		if !allowed[current.Status][next] {
			return models.WorkflowItem{}, invalid("workflow status transition is not allowed")
		}
		p.Status = &next
	}
	if p.Priority != nil {
		priority := strings.TrimSpace(*p.Priority)
		if priority != "low" && priority != "normal" && priority != "high" && priority != "urgent" {
			return models.WorkflowItem{}, invalid("priority must be low, normal, high, or urgent")
		}
		p.Priority = &priority
	}
	if p.AssignedToUserID != nil {
		if *p.AssignedToUserID < 0 {
			return models.WorkflowItem{}, invalid("assignedToUserId must be non-negative")
		}
		ok, err := s.repository.IsActiveWorkflowAssignee(ctx, *p.AssignedToUserID)
		if err != nil {
			return models.WorkflowItem{}, err
		}
		if !ok {
			return models.WorkflowItem{}, invalid("assignee must be an approved active employee")
		}
	}
	return s.repository.UpdateWorkflowItem(ctx, id, actor, p)
}
