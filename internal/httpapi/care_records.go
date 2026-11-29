package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/service"
)

func updateMedicationScheduleStatus(care *service.Care) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		scheduleID, ok := parseNonNegativeID(c, "scheduleId", "scheduleId")
		if !ok {
			return
		}
		var payload struct {
			Status string `json:"status"`
		}
		if err := c.ShouldBindJSON(&payload); err != nil {
			badRequest(c, "Invalid medication schedule status JSON.")
			return
		}
		if err := care.UpdateMedicationScheduleStatus(c.Request.Context(), clientID, scheduleID, payload.Status); err != nil {
			respondError(c, err, "Unable to update medication schedule status.")
			return
		}
		c.Status(http.StatusNoContent)
	}
}

func deactivateAuthorizedContact(care *service.Care) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		contactID, ok := parseNonNegativeID(c, "contactId", "contactId")
		if !ok {
			return
		}
		if err := care.DeactivateAuthorizedContact(c.Request.Context(), clientID, contactID); err != nil {
			respondError(c, err, "Unable to deactivate the authorized contact.")
			return
		}
		c.Status(http.StatusNoContent)
	}
}
