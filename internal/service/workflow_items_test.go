package service

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/aaptha-admin-bk-app/internal/models"
	"github.com/aaptha-admin-bk-app/internal/store"
)

type workflowItemRepositoryStub struct {
	items  map[int64]models.WorkflowItem
	nextID int64
	active map[int64]bool
}

func newWorkflowItemRepositoryStub() *workflowItemRepositoryStub {
	return &workflowItemRepositoryStub{items: make(map[int64]models.WorkflowItem), active: make(map[int64]bool)}
}

func (r *workflowItemRepositoryStub) CreateWorkflowItem(_ context.Context, item models.WorkflowItem, actor int64) (models.WorkflowItem, error) {
	item.ID = r.nextID
	item.CreatedByUserID = actor
	item.TaskKey = fmt.Sprintf("TASK-%03d", item.ID+1)
	r.nextID++
	r.items[item.ID] = item
	return item, nil
}

func (r *workflowItemRepositoryStub) GetWorkflowItem(_ context.Context, id int64) (models.WorkflowItem, error) {
	item, ok := r.items[id]
	if !ok {
		return models.WorkflowItem{}, store.ErrNotFound
	}
	return item, nil
}

func (r *workflowItemRepositoryStub) ListWorkflowItems(_ context.Context, status string, assignee *int64, source string) ([]models.WorkflowItem, error) {
	items := make([]models.WorkflowItem, 0)
	for _, item := range r.items {
		if status != "" && item.Status != status {
			continue
		}
		if assignee != nil && (item.AssignedToUserID == nil || *item.AssignedToUserID != *assignee) {
			continue
		}
		if source != "" && item.SourceType != source {
			continue
		}
		items = append(items, item)
	}
	return items, nil
}

func (r *workflowItemRepositoryStub) UpdateWorkflowItem(_ context.Context, id, _ int64, input models.UpdateWorkflowItemInput) (models.WorkflowItem, error) {
	item, ok := r.items[id]
	if !ok {
		return models.WorkflowItem{}, store.ErrNotFound
	}
	if input.Status != nil {
		item.Status = *input.Status
	}
	if input.Priority != nil {
		item.Priority = *input.Priority
	}
	if input.AssignedToUserID != nil {
		item.AssignedToUserID = input.AssignedToUserID
	}
	if input.DueAt != nil {
		item.DueAt = input.DueAt
	}
	if input.ScheduledAt != nil {
		item.ScheduledAt = input.ScheduledAt
	}
	r.items[id] = item
	return item, nil
}

func (r *workflowItemRepositoryStub) IsActiveWorkflowAssignee(_ context.Context, id int64) (bool, error) {
	return r.active[id], nil
}

func TestWorkflowItemsCreateTaskWithOptionalAssignee(t *testing.T) {
	repo := newWorkflowItemRepositoryStub()
	repo.active[42] = true
	service := NewWorkflowItems(repo)
	assigneeID := int64(42)

	item, err := service.CreateTask(context.Background(), 7, models.CreateWorkflowItemInput{
		Title: "  Call customer  ", AssignedToUserID: &assigneeID,
	})
	if err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}
	if item.Kind != "task" || item.Status != "open" || item.Priority != "normal" {
		t.Fatalf("unexpected task defaults: %+v", item)
	}
	if item.Title != "Call customer" || item.CreatedByUserID != 7 || item.AssignedToUserID == nil || *item.AssignedToUserID != assigneeID {
		t.Fatalf("task fields were not normalized or assigned: %+v", item)
	}

	unassigned, err := service.CreateTask(context.Background(), 7, models.CreateWorkflowItemInput{Title: "Prepare materials"})
	if err != nil {
		t.Fatalf("CreateTask() without assignee error = %v", err)
	}
	if unassigned.AssignedToUserID != nil {
		t.Fatalf("new task should be unassigned, got %v", *unassigned.AssignedToUserID)
	}
}

func TestWorkflowItemsCreateRejectsInvalidAssigneeAndManagedSource(t *testing.T) {
	repo := newWorkflowItemRepositoryStub()
	service := NewWorkflowItems(repo)
	inactiveID := int64(99)

	_, err := service.CreateTask(context.Background(), 7, models.CreateWorkflowItemInput{Title: "Review", AssignedToUserID: &inactiveID})
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("CreateTask() error = %v, want ErrValidation", err)
	}
	_, err = service.CreateTask(context.Background(), 7, models.CreateWorkflowItemInput{Title: "Duplicate source task", SourceType: "employee_onboarding"})
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("CreateTask() managed source error = %v, want ErrValidation", err)
	}
}

func TestWorkflowItemsAssignAfterCreationAndUpdateStatus(t *testing.T) {
	repo := newWorkflowItemRepositoryStub()
	repo.active[42] = true
	service := NewWorkflowItems(repo)
	item, err := service.CreateTask(context.Background(), 7, models.CreateWorkflowItemInput{Title: "Schedule visit"})
	if err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}

	assigneeID := int64(42)
	item, err = service.Update(context.Background(), item.ID, 7, models.UpdateWorkflowItemInput{AssignedToUserID: &assigneeID})
	if err != nil {
		t.Fatalf("Update() assignment error = %v", err)
	}
	if item.AssignedToUserID == nil || *item.AssignedToUserID != assigneeID {
		t.Fatalf("assignee not saved: %+v", item)
	}

	nextStatus := "in_progress"
	item, err = service.Update(context.Background(), item.ID, 7, models.UpdateWorkflowItemInput{Status: &nextStatus})
	if err != nil {
		t.Fatalf("Update() status error = %v", err)
	}
	if item.Status != nextStatus {
		t.Fatalf("status = %q, want %q", item.Status, nextStatus)
	}
	invalidStatus := "not-a-status"
	if _, err := service.Update(context.Background(), item.ID, 7, models.UpdateWorkflowItemInput{Status: &invalidStatus}); !errors.Is(err, ErrValidation) {
		t.Fatalf("Update() invalid transition error = %v, want ErrValidation", err)
	}
}

func TestWorkflowItemsCreateActionInheritsSourceAndCanBeUpdated(t *testing.T) {
	repo := newWorkflowItemRepositoryStub()
	repo.active[24] = true
	service := NewWorkflowItems(repo)
	sourceID := int64(123)
	parent, err := service.CreateTask(context.Background(), 7, models.CreateWorkflowItemInput{
		Title: "Client follow-up", SourceType: "custom_case", SourceID: &sourceID,
	})
	if err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}
	assigneeID := int64(24)
	action, err := service.CreateAction(context.Background(), parent.ID, 7, models.CreateWorkflowItemInput{
		Title: "Confirm appointment", AssignedToUserID: &assigneeID,
	})
	if err != nil {
		t.Fatalf("CreateAction() error = %v", err)
	}
	if action.Kind != "action" || action.ParentItemID == nil || *action.ParentItemID != parent.ID || action.SourceType != parent.SourceType || action.SourceID == nil || *action.SourceID != sourceID {
		t.Fatalf("action did not inherit parent workflow metadata: %+v", action)
	}
	status := "completed"
	updated, err := service.Update(context.Background(), action.ID, 7, models.UpdateWorkflowItemInput{Status: &status})
	if err != nil {
		t.Fatalf("Update() action error = %v", err)
	}
	if updated.Status != status {
		t.Fatalf("action status = %q, want %q", updated.Status, status)
	}
}

func TestWorkflowItemsDomainManagedStatusCannotBeChangedDirectly(t *testing.T) {
	for _, source := range []string{"contact_inquiry", "employee_onboarding", "care_visit", "client_incident"} {
		t.Run(source, func(t *testing.T) {
			repo := newWorkflowItemRepositoryStub()
			item, err := repo.CreateWorkflowItem(context.Background(), models.WorkflowItem{
				Kind: "task", Title: "Domain task", Status: "open", Priority: "normal", SourceType: source,
			}, 7)
			if err != nil {
				t.Fatalf("seed item: %v", err)
			}
			service := NewWorkflowItems(repo)
			status := "in_progress"
			if _, err := service.Update(context.Background(), item.ID, 7, models.UpdateWorkflowItemInput{Status: &status}); !errors.Is(err, ErrValidation) {
				t.Fatalf("Update() error = %v, want ErrValidation", err)
			}
		})
	}
}

func TestWorkflowItemsListValidatesFilters(t *testing.T) {
	service := NewWorkflowItems(newWorkflowItemRepositoryStub())
	if _, err := service.List(context.Background(), "not-a-status", nil, ""); !errors.Is(err, ErrValidation) {
		t.Fatalf("List() invalid status error = %v, want ErrValidation", err)
	}
	negativeAssignee := int64(-1)
	if _, err := service.List(context.Background(), "", &negativeAssignee, ""); !errors.Is(err, ErrValidation) {
		t.Fatalf("List() negative assignee error = %v, want ErrValidation", err)
	}
}
