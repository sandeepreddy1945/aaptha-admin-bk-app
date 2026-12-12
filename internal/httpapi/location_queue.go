package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/models"
	"github.com/aaptha-admin-bk-app/internal/service"
)

// enqueueLocation publishes one location record to the NATS JetStream location stream.
func enqueueLocation(queue *service.LocationQueue) gin.HandlerFunc {
	return func(c *gin.Context) {
		var location models.Location
		if err := c.ShouldBindJSON(&location); err != nil {
			badRequest(c, "Invalid location JSON.")
			return
		}
		if err := queue.Enqueue(c.Request.Context(), location); err != nil {
			respondError(c, err, "Unable to queue the location.")
			return
		}
		c.String(http.StatusOK, "ok")
	}
}

// enqueueLocations publishes a JSON array of location records to the NATS JetStream location stream.
func enqueueLocations(queue *service.LocationQueue) gin.HandlerFunc {
	return func(c *gin.Context) {
		var batch []models.Location
		if err := c.ShouldBindJSON(&batch); err != nil {
			badRequest(c, "Invalid location JSON; expected an array of location records.")
			return
		}
		if err := queue.EnqueueMany(c.Request.Context(), batch); err != nil {
			respondError(c, err, "Unable to queue the locations.")
			return
		}
		c.String(http.StatusOK, "ok")
	}
}
