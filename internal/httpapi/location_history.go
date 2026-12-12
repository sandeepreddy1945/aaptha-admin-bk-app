package httpapi

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/service"
)

const defaultLocationHistoryPageSize = 20

// listLocations returns one page of location records across all employees.
// Query params: page (default 1) and pageSize (default 20, max 100).
func listLocations(locations *service.Locations) gin.HandlerFunc {
	return func(c *gin.Context) {
		page, err := parseIntQuery(c, "page", 1)
		if err != nil {
			badRequest(c, "page must be an integer.")
			return
		}
		pageSize, err := parseIntQuery(c, "pageSize", defaultLocationHistoryPageSize)
		if err != nil {
			badRequest(c, "pageSize must be an integer.")
			return
		}
		result, err := locations.List(c.Request.Context(), page, pageSize)
		if err != nil {
			respondError(c, err, "Unable to load the locations.")
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"locations": result.Locations,
			"page":      result.Page,
			"pageSize":  result.PageSize,
			"total":     result.Total,
		})
	}
}

// listLocationHistory returns one page of location records for the employee id in the path.
// Query params: page (default 1) and pageSize (default 20, max 100).
func listLocationHistory(locations *service.Locations) gin.HandlerFunc {
	return func(c *gin.Context) {
		page, err := parseIntQuery(c, "page", 1)
		if err != nil {
			badRequest(c, "page must be an integer.")
			return
		}
		pageSize, err := parseIntQuery(c, "pageSize", defaultLocationHistoryPageSize)
		if err != nil {
			badRequest(c, "pageSize must be an integer.")
			return
		}
		result, err := locations.ListByEmployeeID(c.Request.Context(), c.Param("employeeId"), page, pageSize)
		if err != nil {
			respondError(c, err, "Unable to load the location history.")
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"locations": result.Locations,
			"page":      result.Page,
			"pageSize":  result.PageSize,
			"total":     result.Total,
		})
	}
}

func parseIntQuery(c *gin.Context, key string, fallback int) (int, error) {
	raw := c.Query(key)
	if raw == "" {
		return fallback, nil
	}
	return strconv.Atoi(raw)
}
