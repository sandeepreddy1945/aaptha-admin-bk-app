package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/service"
)

func updateCarePlanStatus(care *service.Care, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		planID, ok := parseNonNegativeID(c, "carePlanId", "carePlanId")
		if !ok {
			return
		}
		var payload struct {
			Status string `json:"status"`
		}
		if err := c.ShouldBindJSON(&payload); err != nil {
			badRequest(c, "Invalid care plan status JSON.")
			return
		}
		reviewerID, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		if err := care.SetCarePlanStatus(c.Request.Context(), clientID, planID, reviewerID, payload.Status); err != nil {
			respondError(c, err, "Unable to update care plan status.")
			return
		}
		c.Status(http.StatusNoContent)
	}
}
