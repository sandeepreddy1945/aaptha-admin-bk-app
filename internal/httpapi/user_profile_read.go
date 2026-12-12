package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/config"
	"github.com/aaptha-admin-bk-app/internal/logging"
	"github.com/aaptha-admin-bk-app/internal/models"
	"github.com/aaptha-admin-bk-app/internal/store"
)

const (
	defaultUserProfilePageSize = 20
	maxUserProfilePageSize     = 100
)

// listUserProfiles returns one page of user_profile records.
// Query params: page (default 1) and pageSize (default 20, max 100). Pages are cached in Redis per list version.
func listUserProfiles(cfg config.Config, postgres *store.Postgres, userCache *store.RedisCache) gin.HandlerFunc {
	return func(c *gin.Context) {
		page, err := parseIntQuery(c, "page", 1)
		if err != nil {
			badRequest(c, "page must be an integer.")
			return
		}
		pageSize, err := parseIntQuery(c, "pageSize", defaultUserProfilePageSize)
		if err != nil {
			badRequest(c, "pageSize must be an integer.")
			return
		}
		if page < 1 {
			badRequest(c, "page must be at least 1.")
			return
		}
		if pageSize < 1 || pageSize > maxUserProfilePageSize {
			badRequest(c, fmt.Sprintf("pageSize must be between 1 and %d.", maxUserProfilePageSize))
			return
		}

		ctx := c.Request.Context()
		version, cacheReady := userRecordListVersion(ctx, userCache)
		if cacheReady {
			if cached, found := cachedUserRecordPage(ctx, userCache, version, page, pageSize); found {
				c.JSON(http.StatusOK, cached)
				return
			}
		}
		records, total, err := postgres.ListUserProfiles(ctx, pageSize, (page-1)*pageSize)
		if err != nil {
			internalError(c, "Unable to load the user profiles.", err)
			return
		}
		result := models.UserProfilePage{Users: records, Page: page, PageSize: pageSize, Total: total}
		if cacheReady {
			cacheUserRecordPage(ctx, userCache, cfg.UserCacheTTL, version, result)
		}
		c.JSON(http.StatusOK, result)
	}
}

// listEmployeeDirectory returns name, uid and employeeId for every employee so clients can map ids to names.
// The full list is cached in Redis per list version, so it is invalidated on every user_profile sync.
func listEmployeeDirectory(cfg config.Config, postgres *store.Postgres, userCache *store.RedisCache) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		version, cacheReady := userRecordListVersion(ctx, userCache)
		if cacheReady {
			cached, found, err := userCache.GetEmployeeDirectory(ctx, version)
			if err != nil {
				logging.Errorf("read cached employee directory: %v", err)
			} else if found {
				c.JSON(http.StatusOK, gin.H{"employees": cached})
				return
			}
		}
		entries, err := postgres.ListEmployeeDirectory(ctx)
		if err != nil {
			internalError(c, "Unable to load the employee directory.", err)
			return
		}
		if cacheReady {
			if err := userCache.SetEmployeeDirectory(ctx, version, entries, cfg.UserCacheTTL); err != nil {
				logging.Errorf("cache employee directory: %v", err)
			}
		}
		c.JSON(http.StatusOK, gin.H{"employees": entries})
	}
}

// getUserProfileByEmployeeID returns the user_profile record for the employee id in the path (EMP-00001).
func getUserProfileByEmployeeID(cfg config.Config, postgres *store.Postgres, userCache *store.RedisCache) gin.HandlerFunc {
	return func(c *gin.Context) {
		employeeID := strings.ToUpper(strings.TrimSpace(c.Param("employeeId")))
		if employeeID == "" {
			badRequest(c, "employeeId is required.")
			return
		}
		ctx := c.Request.Context()
		if userCache != nil {
			cached, found, err := userCache.GetUserRecordByEmployeeID(ctx, employeeID)
			if err != nil {
				logging.Errorf("read cached user record for employee %s: %v", employeeID, err)
			} else if found {
				c.JSON(http.StatusOK, gin.H{"user": cached})
				return
			}
		}
		record, err := postgres.GetUserProfileByEmpID(ctx, employeeID)
		if errors.Is(err, store.ErrNotFound) {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "The user profile was not found."})
			return
		}
		if err != nil {
			internalError(c, "Unable to load the user profile.", err)
			return
		}
		cacheUserRecord(ctx, userCache, cfg.UserCacheTTL, record)
		c.JSON(http.StatusOK, gin.H{"user": record})
	}
}

// getUserProfileByUID returns the user_profile record for the uid in the path, which is the Casdoor user id.
func getUserProfileByUID(cfg config.Config, postgres *store.Postgres, userCache *store.RedisCache) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := strings.TrimSpace(c.Param("uid"))
		if uid == "" {
			badRequest(c, "uid is required.")
			return
		}
		ctx := c.Request.Context()
		if userCache != nil {
			cached, found, err := userCache.GetUserRecordByCasdoorID(ctx, uid)
			if err != nil {
				logging.Errorf("read cached user record for uid %s: %v", uid, err)
			} else if found {
				c.JSON(http.StatusOK, gin.H{"user": cached})
				return
			}
		}
		record, err := postgres.GetUserProfileByCasdoorID(ctx, uid)
		if errors.Is(err, store.ErrNotFound) {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "The user profile was not found."})
			return
		}
		if err != nil {
			internalError(c, "Unable to load the user profile.", err)
			return
		}
		cacheUserRecord(ctx, userCache, cfg.UserCacheTTL, record)
		c.JSON(http.StatusOK, gin.H{"user": record})
	}
}

// cacheUserRecord stores a record under its Casdoor and employee keys. Cache failures are logged, not returned.
func cacheUserRecord(ctx context.Context, userCache *store.RedisCache, ttl time.Duration, record models.UserProfileRecord) {
	if userCache == nil {
		return
	}
	if err := userCache.SetUserRecord(ctx, record, ttl); err != nil {
		logging.Errorf("cache user record %s: %v", record.CasdoorID, err)
	}
}

// refreshUserRecordCache runs after a user_profile write. It refreshes the record and invalidates cached list pages.
func refreshUserRecordCache(ctx context.Context, userCache *store.RedisCache, ttl time.Duration, record models.UserProfileRecord) {
	if userCache == nil {
		return
	}
	cacheUserRecord(ctx, userCache, ttl, record)
	if err := userCache.BumpUserRecordListVersion(ctx); err != nil {
		logging.Errorf("invalidate cached user record pages: %v", err)
	}
}

// userRecordListVersion returns the current list version. The bool is false when Redis is unavailable,
// in which case list pages are read from and not cached in Redis.
func userRecordListVersion(ctx context.Context, userCache *store.RedisCache) (int64, bool) {
	if userCache == nil {
		return 0, false
	}
	version, err := userCache.UserRecordListVersion(ctx)
	if err != nil {
		logging.Errorf("read cached user record list version: %v", err)
		return 0, false
	}
	return version, true
}

func cachedUserRecordPage(ctx context.Context, userCache *store.RedisCache, version int64, page, pageSize int) (models.UserProfilePage, bool) {
	result, found, err := userCache.GetUserRecordPage(ctx, version, page, pageSize)
	if err != nil {
		logging.Errorf("read cached user record page %d: %v", page, err)
		return models.UserProfilePage{}, false
	}
	return result, found
}

func cacheUserRecordPage(ctx context.Context, userCache *store.RedisCache, ttl time.Duration, version int64, result models.UserProfilePage) {
	if err := userCache.SetUserRecordPage(ctx, version, result.Page, result.PageSize, result, ttl); err != nil {
		logging.Errorf("cache user record page %d: %v", result.Page, err)
	}
}
