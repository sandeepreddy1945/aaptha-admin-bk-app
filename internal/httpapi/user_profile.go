package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	casdoorsdk "github.com/casdoor/casdoor-go-sdk/casdoorsdk"
	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/config"
	"github.com/aaptha-admin-bk-app/internal/logging"
	"github.com/aaptha-admin-bk-app/internal/models"
	"github.com/aaptha-admin-bk-app/internal/store"
)

// maxBulkSyncIDs caps how many Casdoor ids one bulk sync request may carry.
const maxBulkSyncIDs = 100

var errCasdoorUserNotFound = errors.New("casdoor user not found")

type bulkSyncRequest struct {
	CasdoorIDs []string `json:"casdoorIds"`
}

type bulkSyncResponse struct {
	Success []string `json:"success"`
	Error   []string `json:"error"`
}

// syncUserProfile loads the Casdoor user with the given id and upserts it into user_profile.
func syncUserProfile(cfg config.Config, casdoor *casdoorsdk.Client, postgres *store.Postgres, userCache *store.RedisCache) gin.HandlerFunc {
	return func(c *gin.Context) {
		casdoorID := strings.TrimSpace(c.Param("casdoorId"))
		if casdoorID == "" {
			badRequest(c, "casdoorId is required.")
			return
		}
		if !requireCasdoorAdmin(c, cfg, casdoor) {
			return
		}
		record, err := syncCasdoorUser(c.Request.Context(), casdoor, postgres, userCache, cfg.UserCacheTTL, casdoorID)
		switch {
		case errors.Is(err, errCasdoorUserNotFound):
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "The Casdoor user was not found."})
		case err != nil:
			internalError(c, "Unable to sync the user profile.", err)
		default:
			c.JSON(http.StatusOK, gin.H{"user": record})
		}
	}
}

// syncUserProfilesBulk syncs every casdoorId in the body. Ids that fail (not found or any other error)
// go to "error"; the rest go to "success". The response is always 200 when the request is valid.
func syncUserProfilesBulk(cfg config.Config, casdoor *casdoorsdk.Client, postgres *store.Postgres, userCache *store.RedisCache) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !requireCasdoorAdmin(c, cfg, casdoor) {
			return
		}
		var payload bulkSyncRequest
		if err := c.ShouldBindJSON(&payload); err != nil {
			badRequest(c, "Invalid sync JSON; expected a casdoorIds array.")
			return
		}
		if len(payload.CasdoorIDs) > maxBulkSyncIDs {
			badRequest(c, fmt.Sprintf("At most %d casdoorIds can be synced per request.", maxBulkSyncIDs))
			return
		}

		result := bulkSyncResponse{Success: []string{}, Error: []string{}}
		seen := make(map[string]struct{}, len(payload.CasdoorIDs))
		for _, raw := range payload.CasdoorIDs {
			casdoorID := strings.TrimSpace(raw)
			if _, duplicate := seen[casdoorID]; duplicate {
				continue
			}
			seen[casdoorID] = struct{}{}
			if casdoorID == "" {
				result.Error = append(result.Error, raw)
				continue
			}
			if _, err := syncCasdoorUser(c.Request.Context(), casdoor, postgres, userCache, cfg.UserCacheTTL, casdoorID); err != nil {
				logging.Errorf("bulk user profile sync failed for %s: %v", casdoorID, err)
				result.Error = append(result.Error, casdoorID)
				continue
			}
			result.Success = append(result.Success, casdoorID)
		}
		c.JSON(http.StatusOK, result)
	}
}

// requireCasdoorAdmin aborts the request unless the caller is an admin. It returns true when the caller may proceed.
// Auth-disabled local development skips the check, matching the authenticate middleware.
func requireCasdoorAdmin(c *gin.Context, cfg config.Config, casdoor *casdoorsdk.Client) bool {
	if !cfg.AuthEnabled {
		return true
	}
	accessToken := c.GetString(accessTokenContextKey)
	if strings.TrimSpace(accessToken) == "" {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "Authentication required."})
		return false
	}
	caller, err := casdoor.WithAccessToken(accessToken).GetAccount()
	if err != nil {
		internalError(c, "Unable to load the Casdoor account.", err)
		return false
	}
	if caller == nil || !caller.IsAdmin {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "Only admins can sync user profiles."})
		return false
	}
	return true
}

// syncCasdoorUser fetches one Casdoor user by id, upserts it into user_profile and refreshes the Redis cache.
func syncCasdoorUser(ctx context.Context, casdoor *casdoorsdk.Client, postgres *store.Postgres, userCache *store.RedisCache, ttl time.Duration, casdoorID string) (models.UserProfileRecord, error) {
	user, err := casdoor.GetUserByUserId(casdoorID)
	if err != nil {
		return models.UserProfileRecord{}, fmt.Errorf("load Casdoor user %s: %w", casdoorID, err)
	}
	if user == nil {
		return models.UserProfileRecord{}, errCasdoorUserNotFound
	}
	record, err := postgres.SyncUserProfile(ctx, userProfileFromCasdoor(*user))
	if err != nil {
		return models.UserProfileRecord{}, fmt.Errorf("save user profile for %s: %w", casdoorID, err)
	}
	refreshUserRecordCache(ctx, userCache, ttl, record)
	return record, nil
}

// userProfileFromCasdoor maps a Casdoor user onto the user_profile columns.
// A nil DeactiveTS lets the store keep the existing timestamp or set now().
func userProfileFromCasdoor(user casdoorsdk.User) models.UserProfileRecord {
	isDeactivated := user.IsForbidden || user.IsDeleted
	var deactiveTS *time.Time
	if isDeactivated {
		if parsed, err := time.Parse(time.RFC3339, user.DeletedTime); err == nil {
			deactiveTS = &parsed
		}
	}
	return models.UserProfileRecord{
		CasdoorID:     user.Id,
		UserName:      user.Name,
		Org:           user.Owner,
		FullName:      user.DisplayName,
		Email:         user.Email,
		PhoneNumber:   user.Phone,
		IsAdmin:       user.IsAdmin,
		IsDeactivated: isDeactivated,
		DeactiveTS:    deactiveTS,
	}
}
