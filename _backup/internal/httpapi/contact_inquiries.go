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

type publicInquiryRequest struct {
	CustomerName     string `json:"customerName"`
	Email            string `json:"email"`
	Phone            string `json:"phone"`
	Query            string `json:"query"`
	PreferredChannel string `json:"preferredChannel"`
	Website          string `json:"website,omitempty"`
}

func publicContactInquiry(inquiries *service.ContactInquiries) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
		var p publicInquiryRequest
		if err := c.ShouldBindJSON(&p); err != nil {
			if isMaxBytesError(err) {
				c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{"error": "Request is too large."})
				return
			}
			badRequest(c, "Invalid contact inquiry JSON.")
			return
		}
		if strings.TrimSpace(p.Website) != "" {
			c.JSON(http.StatusAccepted, gin.H{"accepted": true})
			return
		}
		_, err := inquiries.SubmitPublic(c.Request.Context(), models.ContactInquiry{CustomerName: p.CustomerName, Email: p.Email, Phone: p.Phone, Query: p.Query, PreferredChannel: p.PreferredChannel})
		if err != nil {
			respondError(c, err, "Unable to submit the contact inquiry.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"accepted": true})
	}
}
func registerContactInquiryRoutes(api *gin.RouterGroup, cfg config.Config, users *service.Users, inquiries *service.ContactInquiries) {
	r := api.Group("/contact-queries")
	staff := requireRoles(cfg, users, "admin", "hr")
	r.GET("", staff, listContactInquiries(inquiries))
	r.GET("/:id", staff, getContactInquiry(inquiries))
	r.PATCH("/:id/status", staff, updateContactInquiryStatus(inquiries, users))
	r.PATCH("/:id/assignee", staff, assignContactInquiry(inquiries, users))
	r.POST("/:id/contact-attempts", staff, recordContactAttempt(inquiries, users))
	r.POST("/:id/actions", staff, addContactInquiryAction(inquiries, users))
	r.POST("/:id/actions/:actionId/complete", staff, completeContactInquiryAction(inquiries, users))
}
func listContactInquiries(s *service.ContactInquiries) gin.HandlerFunc {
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
		items, err := s.List(c.Request.Context(), c.Query("status"), assignee)
		if err != nil {
			respondError(c, err, "Unable to list contact inquiries.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"contactQueries": items})
	}
}
func getContactInquiry(s *service.ContactInquiries) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseNonNegativeID(c, "id", "inquiry id")
		if !ok {
			return
		}
		item, err := s.Get(c.Request.Context(), id)
		if err != nil {
			respondError(c, err, "Unable to load the contact inquiry.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"contactQuery": item})
	}
}
func updateContactInquiryStatus(s *service.ContactInquiries, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseNonNegativeID(c, "id", "inquiry id")
		if !ok {
			return
		}
		var p models.ContactInquiryStatusUpdate
		if err := c.ShouldBindJSON(&p); err != nil {
			badRequest(c, "Invalid contact inquiry status JSON.")
			return
		}
		actor, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		if err := s.UpdateStatus(c.Request.Context(), id, actor, p); err != nil {
			respondError(c, err, "Unable to update contact inquiry status.")
			return
		}
		item, err := s.Get(c.Request.Context(), id)
		if err != nil {
			respondError(c, err, "Unable to reload the contact inquiry.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"contactQuery": item})
	}
}
func assignContactInquiry(s *service.ContactInquiries, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseNonNegativeID(c, "id", "inquiry id")
		if !ok {
			return
		}
		var p struct {
			AssignedToUserID *int64 `json:"assignedToUserId"`
		}
		if err := c.ShouldBindJSON(&p); err != nil {
			badRequest(c, "Invalid contact inquiry assignee JSON.")
			return
		}
		actor, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		if err := s.Assign(c.Request.Context(), id, actor, p.AssignedToUserID); err != nil {
			respondError(c, err, "Unable to assign the contact inquiry.")
			return
		}
		item, err := s.Get(c.Request.Context(), id)
		if err != nil {
			respondError(c, err, "Unable to reload the contact inquiry.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"contactQuery": item})
	}
}
func recordContactAttempt(s *service.ContactInquiries, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseNonNegativeID(c, "id", "inquiry id")
		if !ok {
			return
		}
		var p models.ContactAttemptInput
		if err := c.ShouldBindJSON(&p); err != nil {
			badRequest(c, "Invalid contact attempt JSON.")
			return
		}
		actor, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		item, err := s.RecordAttempt(c.Request.Context(), id, actor, p)
		if err != nil {
			respondError(c, err, "Unable to record the contact attempt.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"contactQuery": item})
	}
}
func addContactInquiryAction(s *service.ContactInquiries, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseNonNegativeID(c, "id", "inquiry id")
		if !ok {
			return
		}
		var p models.ContactInquiryActionInput
		if err := c.ShouldBindJSON(&p); err != nil {
			badRequest(c, "Invalid contact inquiry action JSON.")
			return
		}
		actor, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		item, err := s.AddAction(c.Request.Context(), id, actor, p)
		if err != nil {
			respondError(c, err, "Unable to add inquiry action.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"action": item})
	}
}
func completeContactInquiryAction(s *service.ContactInquiries, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseNonNegativeID(c, "id", "inquiry id")
		if !ok {
			return
		}
		action, ok := parseNonNegativeID(c, "actionId", "action id")
		if !ok {
			return
		}
		actor, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		if err := s.CompleteAction(c.Request.Context(), id, action, actor); err != nil {
			respondError(c, err, "Unable to complete inquiry action.")
			return
		}
		c.Status(http.StatusNoContent)
	}
}
