package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/config"
	"github.com/aaptha-admin-bk-app/internal/models"
	"github.com/aaptha-admin-bk-app/internal/service"
	"github.com/aaptha-admin-bk-app/internal/store"
)

type workflowHTTPRepository struct {
	items  map[int64]models.WorkflowItem
	nextID int64
	active map[int64]bool
}

func newWorkflowHTTPRepository() *workflowHTTPRepository {
	return &workflowHTTPRepository{items: make(map[int64]models.WorkflowItem), active: map[int64]bool{42: true}}
}

func (r *workflowHTTPRepository) CreateWorkflowItem(_ context.Context, item models.WorkflowItem, actor int64) (models.WorkflowItem, error) {
	item.ID = r.nextID
	item.CreatedByUserID = actor
	item.TaskKey = fmt.Sprintf("TASK-%03d", item.ID+1)
	r.nextID++
	r.items[item.ID] = item
	return item, nil
}

func (r *workflowHTTPRepository) GetWorkflowItem(_ context.Context, id int64) (models.WorkflowItem, error) {
	item, ok := r.items[id]
	if !ok {
		return models.WorkflowItem{}, store.ErrNotFound
	}
	if item.Kind == "task" {
		for _, child := range r.items {
			if child.ParentItemID != nil && *child.ParentItemID == id {
				item.Actions = append(item.Actions, child)
			}
		}
	}
	return item, nil
}

func (r *workflowHTTPRepository) ListWorkflowItems(_ context.Context, status string, assignee *int64, source string) ([]models.WorkflowItem, error) {
	items := make([]models.WorkflowItem, 0)
	for _, item := range r.items {
		if item.Kind != "task" || (status != "" && item.Status != status) || (source != "" && item.SourceType != source) {
			continue
		}
		if assignee != nil && (item.AssignedToUserID == nil || *item.AssignedToUserID != *assignee) {
			continue
		}
		items = append(items, item)
	}
	return items, nil
}

func (r *workflowHTTPRepository) UpdateWorkflowItem(_ context.Context, id, _ int64, input models.UpdateWorkflowItemInput) (models.WorkflowItem, error) {
	item, ok := r.items[id]
	if !ok {
		return models.WorkflowItem{}, store.ErrNotFound
	}
	if input.Status != nil {
		item.Status = *input.Status
	}
	if input.AssignedToUserID != nil {
		item.AssignedToUserID = input.AssignedToUserID
	}
	if input.Priority != nil {
		item.Priority = *input.Priority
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

func (r *workflowHTTPRepository) IsActiveWorkflowAssignee(_ context.Context, id int64) (bool, error) {
	return r.active[id], nil
}

func TestWorkflowItemRoutesCreateAssignAndTrackProgress(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := newWorkflowHTTPRepository()
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(uidContextKey, "local-development")
		c.Next()
	})
	api := router.Group("/api/v1")
	registerWorkflowItemRoutes(api, config.Config{}, nil, service.NewWorkflowItems(repo))

	request := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}

	created := request(http.MethodPost, "/api/v1/workflow-items", `{"title":"Call client","assignedToUserId":42}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create task status = %d, body = %s", created.Code, created.Body.String())
	}
	var createdBody struct {
		WorkflowItem models.WorkflowItem `json:"workflowItem"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &createdBody); err != nil {
		t.Fatalf("decode created task: %v", err)
	}
	if createdBody.WorkflowItem.TaskKey != "TASK-001" || createdBody.WorkflowItem.AssignedToUserID == nil || *createdBody.WorkflowItem.AssignedToUserID != 42 {
		t.Fatalf("created task missing key or assignee: %+v", createdBody.WorkflowItem)
	}

	unassigned := request(http.MethodPost, "/api/v1/workflow-items", `{"title":"Prepare documents"}`)
	if unassigned.Code != http.StatusCreated {
		t.Fatalf("create unassigned task status = %d, body = %s", unassigned.Code, unassigned.Body.String())
	}
	assigned := request(http.MethodPatch, "/api/v1/workflow-items/1", `{"assignedToUserId":42}`)
	if assigned.Code != http.StatusOK {
		t.Fatalf("assign existing task status = %d, body = %s", assigned.Code, assigned.Body.String())
	}
	var assignedBody struct {
		WorkflowItem models.WorkflowItem `json:"workflowItem"`
	}
	if err := json.Unmarshal(assigned.Body.Bytes(), &assignedBody); err != nil {
		t.Fatalf("decode assigned task: %v", err)
	}
	if assignedBody.WorkflowItem.TaskKey != "TASK-002" || assignedBody.WorkflowItem.AssignedToUserID == nil || *assignedBody.WorkflowItem.AssignedToUserID != 42 {
		t.Fatalf("updated task missing key or assignee: %+v", assignedBody.WorkflowItem)
	}

	createdAction := request(http.MethodPost, "/api/v1/workflow-items/1/actions", `{"title":"Confirm appointment"}`)
	if createdAction.Code != http.StatusCreated {
		t.Fatalf("create action status = %d, body = %s", createdAction.Code, createdAction.Body.String())
	}
	var actionBody struct {
		WorkflowItem models.WorkflowItem `json:"workflowItem"`
	}
	if err := json.Unmarshal(createdAction.Body.Bytes(), &actionBody); err != nil {
		t.Fatalf("decode created action: %v", err)
	}
	if actionBody.WorkflowItem.TaskKey != "TASK-003" || actionBody.WorkflowItem.Kind != "action" {
		t.Fatalf("created action missing generated key or action kind: %+v", actionBody.WorkflowItem)
	}

	statusUpdated := request(http.MethodPatch, "/api/v1/workflow-items/2", `{"status":"in_progress"}`)
	if statusUpdated.Code != http.StatusOK {
		t.Fatalf("update action status = %d, body = %s", statusUpdated.Code, statusUpdated.Body.String())
	}

	listed := request(http.MethodGet, "/api/v1/workflow-items", "")
	if listed.Code != http.StatusOK {
		t.Fatalf("list tasks status = %d, body = %s", listed.Code, listed.Body.String())
	}
	var listBody struct {
		WorkflowItems []models.WorkflowItem `json:"workflowItems"`
	}
	if err := json.Unmarshal(listed.Body.Bytes(), &listBody); err != nil {
		t.Fatalf("decode task list: %v", err)
	}
	if len(listBody.WorkflowItems) != 2 || listBody.WorkflowItems[1].TaskKey == "" {
		t.Fatalf("unexpected task list: %+v", listBody.WorkflowItems)
	}
}
