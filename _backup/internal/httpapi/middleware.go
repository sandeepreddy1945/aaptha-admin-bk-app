package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	casdoorsdk "github.com/casdoor/casdoor-go-sdk/casdoorsdk"
	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/config"
	"github.com/aaptha-admin-bk-app/internal/service"
	"github.com/aaptha-admin-bk-app/internal/store"
)

const (
	uidContextKey         = "authUID"
	tokenContextKey       = "authClaims"
	accessTokenContextKey = "authAccessToken"
)

func cors(cfg config.Config) gin.HandlerFunc {
	allowed := make(map[string]struct{}, len(cfg.AllowedOrigins))
	for _, origin := range cfg.AllowedOrigins {
		if value := strings.TrimSpace(origin); value != "" {
			allowed[value] = struct{}{}
		}
	}
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if _, ok := allowed[origin]; ok && origin != "" {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Vary", "Origin")
			c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type")
			c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			c.Header("Access-Control-Max-Age", "600")
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

func authenticate(cfg config.Config, casdoor *casdoorsdk.Client) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !cfg.AuthEnabled {
			c.Set(uidContextKey, "local-development")
			c.Next()
			return
		}
		parts := strings.Fields(c.GetHeader("Authorization"))
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "A Casdoor Bearer token is required."})
			return
		}

		claims, err := casdoor.ParseJwtToken(parts[1])
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "The Casdoor token is invalid or expired."})
			return
		}
		uid := strings.TrimSpace(claims.Id)
		if uid == "" {
			uid = strings.TrimSpace(claims.Subject)
		}
		if uid == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "The Casdoor token does not identify a user."})
			return
		}

		roleNames := make([]string, 0, len(claims.Roles))
		for _, role := range claims.Roles {
			if role != nil {
				roleNames = append(roleNames, role.Name)
			}
		}
		c.Set(uidContextKey, uid)
		c.Set(accessTokenContextKey, parts[1])
		c.Set(tokenContextKey, map[string]interface{}{
			"accessToken": parts[1],
			"email":       claims.Email,
			"name":        claims.DisplayName,
			"roles":       roleNames,
		})
		c.Next()
	}
}

func requireRoles(cfg config.Config, users *service.Users, allowed ...string) gin.HandlerFunc {
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, role := range allowed {
		allowedSet[strings.ToLower(role)] = struct{}{}
	}
	return func(c *gin.Context) {
		if !cfg.AuthEnabled {
			c.Next()
			return
		}
		uidValue, ok := c.Get(uidContextKey)
		if !ok {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "Authentication required."})
			return
		}
		uid, ok := uidValue.(string)
		if !ok || uid == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "Authentication required."})
			return
		}

		claims, _ := c.Get(tokenContextKey)
		roles := extractRoles(claims)
		profile, err := users.GetByUID(c.Request.Context(), uid)
		if err != nil && err != store.ErrNotFound {
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "Unable to authorize this request."})
			return
		}
		if err == nil {
			if profile.AccountStatus == "pending" || profile.AccountStatus == "rejected" || profile.EmploymentStatus == "deactivated" {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "This account is not approved for this operation."})
				return
			}
			for _, value := range append([]string{profile.Role}, profile.Roles...) {
				addRoleValues(roles, value)
			}
		}
		for role := range roles {
			if _, ok := allowedSet[role]; ok {
				c.Next()
				return
			}
		}
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "This account is not authorized for this operation."})
	}
}

func profileAccess(cfg config.Config, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !cfg.AuthEnabled {
			c.Next()
			return
		}

		uidValue, ok := c.Get(uidContextKey)
		uid, validUID := uidValue.(string)
		if !ok || !validUID || uid == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "Authentication required."})
			return
		}

		claims, _ := c.Get(tokenContextKey)
		roles := extractRoles(claims)
		actor, err := users.GetByUID(c.Request.Context(), uid)
		if err != nil && err != store.ErrNotFound {
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "Unable to authorize this request."})
			return
		}
		if err == nil {
			if actor.AccountStatus == "pending" || actor.AccountStatus == "rejected" || actor.EmploymentStatus == "deactivated" {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "This account is not approved for this operation."})
				return
			}
			for _, value := range append([]string{actor.Role}, actor.Roles...) {
				addRoleValues(roles, value)
			}
		}
		if _, isAdmin := roles["admin"]; isAdmin {
			c.Next()
			return
		}
		if _, isHR := roles["hr"]; isHR {
			c.Next()
			return
		}

		if err != nil {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "This account is not authorized for this operation."})
			return
		}
		if rawUserID := c.Param("id"); rawUserID != "" {
			userID, err := strconv.ParseInt(rawUserID, 10, 64)
			if err != nil || userID < 0 {
				c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "The requested user profile was not found."})
				return
			}
			target, err := users.GetByID(c.Request.Context(), userID)
			if err != nil {
				c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "The requested user profile was not found."})
				return
			}
			if target.UID != uid {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "This account is not authorized for this operation."})
				return
			}
			c.Next()
			return
		}
		target, err := users.Get(c.Request.Context(), c.Param("emailId"))
		if err != nil {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "The requested user profile was not found."})
			return
		}
		if target.UID != uid {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "This account is not authorized for this operation."})
			return
		}
		c.Next()
	}
}

func extractRoles(value interface{}) map[string]struct{} {
	roles := make(map[string]struct{})
	claims, ok := value.(map[string]interface{})
	if !ok {
		return roles
	}
	addRoleValue := func(value interface{}) {
		switch values := value.(type) {
		case string:
			addRoleValues(roles, values)
		case []interface{}:
			for _, item := range values {
				if role, ok := item.(string); ok {
					addRoleValues(roles, role)
				}
			}
		case []string:
			for _, role := range values {
				addRoleValues(roles, role)
			}
		}
	}
	addRoleValue(claims["role"])
	addRoleValue(claims["roles"])
	return roles
}

func addRoleValues(roles map[string]struct{}, value string) {
	for _, role := range strings.Split(value, ",") {
		if role = strings.ToLower(strings.TrimSpace(role)); role != "" {
			roles[role] = struct{}{}
		}
	}
}
