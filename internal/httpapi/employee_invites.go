package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/service"
)

type inviteEmployeeRequest struct {
	Name  string   `json:"name"`
	Email string   `json:"email"`
	Cc    []string `json:"cc"`
}

// inviteEmployee emails the onboarding form link to a new employee.
func inviteEmployee(invites *service.OnboardingInvites) gin.HandlerFunc {
	return func(c *gin.Context) {
		if invites == nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "Onboarding invites are not configured."})
			return
		}
		var request inviteEmployeeRequest
		if err := c.ShouldBindJSON(&request); err != nil {
			badRequest(c, "Invalid invite JSON; expected name, email and optional cc.")
			return
		}
		sent, err := invites.Invite(c.Request.Context(), service.InviteRequest{
			Name:  request.Name,
			Email: request.Email,
			Cc:    request.Cc,
		})
		if err != nil {
			respondError(c, err, "Unable to send the onboarding invite.")
			return
		}
		c.JSON(http.StatusOK, sent)
	}
}
