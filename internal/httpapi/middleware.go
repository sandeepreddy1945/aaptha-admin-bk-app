package httpapi

import (
	"net/http"
	"strings"

	casdoorsdk "github.com/casdoor/casdoor-go-sdk/casdoorsdk"
	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/config"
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

// optionalAuthenticate runs authenticate only when an Authorization header is sent. Requests without one continue anonymously.
func optionalAuthenticate(cfg config.Config, casdoor *casdoorsdk.Client) gin.HandlerFunc {
	auth := authenticate(cfg, casdoor)
	return func(c *gin.Context) {
		if cfg.AuthEnabled && strings.TrimSpace(c.GetHeader("Authorization")) == "" {
			c.Next()
			return
		}
		auth(c)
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
