package httpapi

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/messaging"
	"github.com/aaptha-admin-bk-app/internal/models"
	"github.com/aaptha-admin-bk-app/internal/service"
	"github.com/aaptha-admin-bk-app/internal/store"
)

func createLocation(locations *service.Locations) gin.HandlerFunc {
	return func(c *gin.Context) {
		var location models.Location
		if err := c.ShouldBindJSON(&location); err != nil {
			badRequest(c, "Invalid location JSON.")
			return
		}
		location, err := locations.Create(c.Request.Context(), location)
		if err != nil {
			respondError(c, err, "Unable to create the location.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"location": location})
	}
}

// respondError maps service and store errors to HTTP status codes. Storage-unavailable
// cases belong to services that are not restored yet, so they fall through to the default.
func respondError(c *gin.Context, err error, fallback string) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, store.ErrConflict):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	case errors.Is(err, service.ErrPartialMutation):
		c.JSON(http.StatusBadGateway, gin.H{"error": "Partial mutation: the affected record may be in an inconsistent state; verify it before retrying."})
	case errors.Is(err, service.ErrValidation):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, messaging.ErrNotConfigured):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "NATS is not configured."})
	default:
		internalError(c, fallback, err)
	}
}
