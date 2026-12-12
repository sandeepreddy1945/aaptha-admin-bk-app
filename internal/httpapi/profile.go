package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	casdoorsdk "github.com/casdoor/casdoor-go-sdk/casdoorsdk"
	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/config"
	"github.com/aaptha-admin-bk-app/internal/logging"
	"github.com/aaptha-admin-bk-app/internal/models"
	"github.com/aaptha-admin-bk-app/internal/store"
)

// profileResponse is the user_profile row plus the fields only Casdoor holds.
type profileResponse struct {
	models.UserProfileRecord
	FirstName string   `json:"firstName"`
	LastName  string   `json:"lastName"`
	Address   string   `json:"address"`
	PhotoURL  string   `json:"photoURL"`
	Roles     []string `json:"roles"`
}

// getProfile returns the caller's user_profile row plus Casdoor-only details.
// Details come from the Redis cache when present, otherwise from Casdoor (the same account lookup as /auth/me).
// force=true bypasses the cache, reloads the account from Casdoor, and writes the result back to user_profile and the cache.
func getProfile(cfg config.Config, casdoor *casdoorsdk.Client, postgres *store.Postgres, userCache *store.RedisCache) gin.HandlerFunc {
	return func(c *gin.Context) {
		force := false
		if raw := c.Query("force"); raw != "" {
			parsed, err := strconv.ParseBool(raw)
			if err != nil {
				badRequest(c, "force must be true or false.")
				return
			}
			force = parsed
		}
		accessToken := c.GetString(accessTokenContextKey)
		if strings.TrimSpace(accessToken) == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "Authentication required."})
			return
		}
		uid := strings.TrimSpace(c.GetString(uidContextKey))
		if uid == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "Authentication required."})
			return
		}
		ctx := c.Request.Context()

		record, err := postgres.GetUserProfileByCasdoorID(ctx, uid)
		if errors.Is(err, store.ErrNotFound) {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "The user profile has not been synced yet."})
			return
		}
		if err != nil {
			internalError(c, "Unable to load the user profile.", err)
			return
		}

		var details models.UserProfile
		if force {
			account, err := loadCasdoorAccount(casdoor, accessToken, uid)
			if errors.Is(err, errCasdoorUserNotFound) {
				c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "The Casdoor account was not found."})
				return
			}
			if err != nil {
				internalError(c, "Unable to load the Casdoor account.", err)
				return
			}
			record, err = postgres.SyncUserProfile(ctx, userProfileFromCasdoor(*account))
			if err != nil {
				internalError(c, "Unable to save the refreshed user profile.", err)
				return
			}
			details = profileDetailsFromCasdoor(*account)
			cacheCasdoorDetails(ctx, userCache, cfg.UserCacheTTL, uid, details)
		} else if cached, found := cachedCasdoorDetails(ctx, userCache, uid); found {
			details = cached
		} else {
			account, err := loadCasdoorAccount(casdoor, accessToken, uid)
			if errors.Is(err, errCasdoorUserNotFound) {
				c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "The Casdoor account was not found."})
				return
			}
			if err != nil {
				internalError(c, "Unable to load the Casdoor account.", err)
				return
			}
			details = profileDetailsFromCasdoor(*account)
			cacheCasdoorDetails(ctx, userCache, cfg.UserCacheTTL, uid, details)
		}

		c.JSON(http.StatusOK, gin.H{"user": profileResponse{
			UserProfileRecord: record,
			FirstName:         details.FirstName,
			LastName:          details.LastName,
			Address:           details.Address,
			PhotoURL:          details.PhotoURL,
			Roles:             details.Roles,
		}})
	}
}

// loadCasdoorAccount loads the account behind the access token (same lookup as /auth/me).
// It fails when the token belongs to a different user than uid.
func loadCasdoorAccount(casdoor *casdoorsdk.Client, accessToken, uid string) (*casdoorsdk.User, error) {
	account, err := casdoor.WithAccessToken(accessToken).GetAccount()
	if err != nil {
		return nil, err
	}
	if account == nil {
		return nil, errCasdoorUserNotFound
	}
	if account.Id != uid {
		return nil, errCasdoorUserNotFound
	}
	return account, nil
}

// profileDetailsFromCasdoor maps the Casdoor-only fields kept in the cache.
func profileDetailsFromCasdoor(user casdoorsdk.User) models.UserProfile {
	roles := make([]string, 0, len(user.Roles))
	for _, role := range user.Roles {
		if role != nil && strings.TrimSpace(role.Name) != "" {
			roles = append(roles, role.Name)
		}
	}
	return models.UserProfile{
		FirstName: user.FirstName,
		LastName:  user.LastName,
		Address:   joinAddress(user.Address),
		PhotoURL:  user.Avatar,
		Roles:     roles,
	}
}

func joinAddress(parts []string) string {
	values := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			values = append(values, part)
		}
	}
	return strings.Join(values, ", ")
}

func cachedCasdoorDetails(ctx context.Context, userCache *store.RedisCache, uid string) (models.UserProfile, bool) {
	if userCache == nil {
		return models.UserProfile{}, false
	}
	details, found, err := userCache.GetCasdoorProfile(ctx, uid)
	if err != nil {
		logging.Errorf("read cached Casdoor profile for %s: %v", uid, err)
		return models.UserProfile{}, false
	}
	return details, found
}

func cacheCasdoorDetails(ctx context.Context, userCache *store.RedisCache, ttl time.Duration, uid string, details models.UserProfile) {
	if userCache == nil {
		return
	}
	if err := userCache.SetCasdoorProfile(ctx, uid, details, ttl); err != nil {
		logging.Errorf("cache Casdoor profile for %s: %v", uid, err)
	}
}
