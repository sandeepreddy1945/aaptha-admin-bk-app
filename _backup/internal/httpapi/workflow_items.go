package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/config"
	"github.com/aaptha-admin-bk-app/internal/models"
	"github.com/aaptha-admin-bk-app/internal/service"
)

func registerWorkflowItemRoutes(api *gin.RouterGroup, cfg config.Config, users *service.Users, items *service.WorkflowItems) {
	routes := api.Group("/workflow-items", requireRoles(cfg, users, "admin", "hr"))
	routes.GET("", listWorkflowItems(items))
	routes.POST("", createWorkflowTask(items, users))
	routes.GET("/:id", getWorkflowItem(items))
	routes.PATCH("/:id", updateWorkflowItem(items, users))
	routes.POST("/:id/actions", createWorkflowAction(items, users))
}

func listWorkflowItems(s *service.WorkflowItems) gin.HandlerFunc {
	return func(c *gin.Context) {
		var assignee *int64
		if raw := strings.TrimSpace(c.Query("assignedToUserId")); raw != "" {
			id, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || id < 0 {
				badRequest(c, "assignedToUserId must be a non-negative integer.")
				return
			}
			assignee = &id
		}
		items, err := s.List(c.Request.Context(), c.Query("status"), assignee, c.Query("sourceType"))
		if err != nil {
			respondError(c, err, "Unable to list workflow items.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"workflowItems": items})
	}
}

func createWorkflowTask(s *service.WorkflowItems, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		var input models.CreateWorkflowItemInput
		if err := c.ShouldBindJSON(&input); err != nil {
			badRequest(c, "Invalid workflow task JSON.")
			return
		}
		actor, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		item, err := s.CreateTask(c.Request.Context(), actor, input)
		if err != nil {
			respondError(c, err, "Unable to create workflow task.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"workflowItem": item})
	}
}

func getWorkflowItem(s *service.WorkflowItems) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseNonNegativeID(c, "id", "workflow item id")
		if !ok {
			return
		}
		item, err := s.Get(c.Request.Context(), id)
		if err != nil {
			respondError(c, err, "Unable to load workflow item.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"workflowItem": item})
	}
}

func updateWorkflowItem(s *service.WorkflowItems, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseNonNegativeID(c, "id", "workflow item id")
		if !ok {
			return
		}
		var input models.UpdateWorkflowItemInput
		if err := c.ShouldBindJSON(&input); err != nil {
			badRequest(c, "Invalid workflow item update JSON.")
			return
		}
		actor, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		item, err := s.Update(c.Request.Context(), id, actor, input)
		if err != nil {
			respondError(c, err, "Unable to update workflow item.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"workflowItem": item})
	}
}

func createWorkflowAction(s *service.WorkflowItems, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		parentID, ok := parseNonNegativeID(c, "id", "parent workflow item id")
		if !ok {
			return
		}
		var input models.CreateWorkflowItemInput
		if err := c.ShouldBindJSON(&input); err != nil {
			badRequest(c, "Invalid workflow action JSON.")
			return
		}
		actor, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		item, err := s.CreateAction(c.Request.Context(), parentID, actor, input)
		if err != nil {
			respondError(c, err, "Unable to create workflow action.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"workflowItem": item})
	}
}
