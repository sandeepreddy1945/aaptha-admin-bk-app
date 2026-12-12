package httpapi

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	casdoorsdk "github.com/casdoor/casdoor-go-sdk/casdoorsdk"

	"github.com/aaptha-admin-bk-app/internal/config"
	"github.com/aaptha-admin-bk-app/internal/logging"
	"github.com/aaptha-admin-bk-app/internal/messaging"
	"github.com/aaptha-admin-bk-app/internal/remotecfg"
	"github.com/aaptha-admin-bk-app/internal/service"
)

// NewRouter registers global middleware and /api/v1/auth/me. Other endpoint routes were removed; originals are in _backup/.
func NewRouter(cfg config.Config, casdoor *casdoorsdk.Client, users *service.Users, profiles *service.Profiles, clients *service.Clients, clientFiles *service.ClientFiles, billing *service.Billing, onboarding *service.Onboarding, care *service.Care, inquiries *service.ContactInquiries, workflowItems *service.WorkflowItems, identifiers *service.Identifiers, addresses *service.Addresses, locations *service.Locations, remoteConfig *remotecfg.Service, messages *messaging.Broker) *gin.Engine {
	router := gin.New()
	router.Use(gin.LoggerWithWriter(logging.Writer()), gin.RecoveryWithWriter(logging.Writer()), cors(cfg))

	api := router.Group("/api/v1")
	api.Use(authenticate(cfg, casdoor))
	api.GET("/auth/me", getCurrentIdentity(casdoor))
	return router
}

func getCurrentIdentity(casdoor *casdoorsdk.Client) gin.HandlerFunc {
	return func(c *gin.Context) {
		accessToken := c.GetString(accessTokenContextKey)
		if strings.TrimSpace(accessToken) == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "Authentication required."})
			return
		}
		user, err := casdoor.WithAccessToken(accessToken).GetAccount()
		if err != nil {
			internalError(c, "Unable to load the Casdoor account.", err)
			return
		}
		if user == nil {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "The Casdoor account was not found."})
			return
		}
		user.Password = ""
		user.PasswordSalt = ""
		c.JSON(http.StatusOK, user)
	}
}

func internalError(c *gin.Context, message string, cause ...error) {
	if len(cause) > 0 && cause[0] != nil {
		logging.Errorf("%s: %v", message, cause[0])
	} else {
		logging.Errorf("%s", message)
	}
	c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": message})
}
