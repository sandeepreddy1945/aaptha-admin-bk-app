package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/models"
	"github.com/aaptha-admin-bk-app/internal/service"
)

// createLocations accepts a JSON array of location records and creates them all or none.
func createLocations(locations *service.Locations) gin.HandlerFunc {
	return func(c *gin.Context) {
		var batch []models.Location
		if err := c.ShouldBindJSON(&batch); err != nil {
			badRequest(c, "Invalid location JSON; expected an array of location records.")
			return
		}
		created, err := locations.CreateMany(c.Request.Context(), batch)
		if err != nil {
			respondError(c, err, "Unable to create the locations.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"locations": created})
	}
}
