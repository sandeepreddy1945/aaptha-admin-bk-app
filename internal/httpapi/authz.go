package httpapi

import (
	"net/http"
	"strings"

	casdoorsdk "github.com/casdoor/casdoor-go-sdk/casdoorsdk"
	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/config"
)

// requireCasdoorRoles allows the request when the caller is a Casdoor admin or has one of the allowed role names.
// With no allowed names it is admin-only. Auth-disabled local development skips the check.
func requireCasdoorRoles(cfg config.Config, casdoor *casdoorsdk.Client, allowed ...string) gin.HandlerFunc {
	return casdoorRoleGuard(cfg, casdoor, false, allowed...)
}

// requireCasdoorRolesOrAnonymous is requireCasdoorRoles, except requests without an access token pass through.
// Used for the NATS location publish endpoints while anonymous publishing is allowed; disable by switching to requireCasdoorRoles.
func requireCasdoorRolesOrAnonymous(cfg config.Config, casdoor *casdoorsdk.Client, allowed ...string) gin.HandlerFunc {
	return casdoorRoleGuard(cfg, casdoor, true, allowed...)
}

func casdoorRoleGuard(cfg config.Config, casdoor *casdoorsdk.Client, allowAnonymous bool, allowed ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !cfg.AuthEnabled {
			c.Next()
			return
		}
		accessToken := c.GetString(accessTokenContextKey)
		if strings.TrimSpace(accessToken) == "" {
			if allowAnonymous {
				c.Next()
				return
			}
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "Authentication required."})
			return
		}
		caller, err := casdoor.WithAccessToken(accessToken).GetAccount()
		if err != nil {
			internalError(c, "Unable to load the Casdoor account.", err)
			return
		}
		if caller == nil || !hasAnyCasdoorRole(caller, allowed) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "You do not have permission for this operation."})
			return
		}
		c.Next()
	}
}

func hasAnyCasdoorRole(caller *casdoorsdk.User, allowed []string) bool {
	if caller.IsAdmin {
		return true
	}
	for _, role := range caller.Roles {
		if role == nil {
			continue
		}
		for _, name := range allowed {
			if role.Name == name {
				return true
			}
		}
	}
	return false
}
